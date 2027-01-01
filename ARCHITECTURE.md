# Architecture

goSSMS is an application layer (`internal/tui`) that wires an
application-agnostic TUI library to SQL Server via `gosmo`. The library is
`github.com/radix29/tuikit`, the author's own module (sibling checkout
`~/go/tuikit`, its `README.md` and `ARCHITECTURE.md`), extracted from this repo
on 2026-11-12.

## Why split this way

`tuikit` holds all rendering, focus, scrolling and drag/resize logic exactly
once, over generic `Rect`s, `TreeNode`s with an `any` `Tag`, and string rows —
it knows nothing of databases. `tui` never re-implements widget mechanics; it
supplies data and callbacks (`OnExpand`, `OnSelect`, button `Action`s).

**Invariant: tuikit imports nothing of goSSMS or `gosmo`.** As its own module
it could not compile against them anyway; its only external dependencies are
tcell and displaywidth, and `TestTuikitImportsOnlyItsDeclaredDependencies`
(tuikit's `core/imports_test.go`) pins that list. A widget mechanic goSSMS
needs is added to tuikit, not worked around here (`CLAUDE.md` § Changing gosmo
or tuikit).

**Invariant: `internal/cli` must not reach `internal/tui`, tcell, or any
tuikit package.** The one T-SQL lexer it shares with the editor is
`internal/sqltext`, outside tuikit. The
command line runs without a screen, and `tuikit/core` is not the leaf it looks
like — it imports tcell — so the CLI measures display width with
`displaywidth.String` directly (the function `core.DisplayWidth` wraps).
`TestNoTUIImports` (`internal/cli/imports_test.go`) runs

```bash
cd internal/cli && go list -deps ./... ../scripting | grep -E 'internal/tui|radix29/tuikit|tcell'
```

and fails on any match, naming the import chain.
The other direction is allowed for two leaves only: `internal/tui` imports
`internal/cli/safety` for its destructive-statement warning
(`safety.Destructive`), and `internal/cli/output` for the `.jsonl` Export Data
writes. `internal/dataload`, which both sides share, imports those two and
`spec` as well, and nothing else under `internal/cli`.
`internal/scripting` is a root of its own there: it is the Script As table the
TUI and the command line's script commands share, held headless on its own
account.

## Which document owns what

A rule stated twice drifts. State it once, in its owner; elsewhere summarize in
a sentence and link.

| Document | Authoritative for |
|---|---|
| `CLAUDE.md` | Working rules for every task, and where to read next. Short — loads every session |
| `docs/ui-rules.md` | The enforceable form of every `internal/tui` idiom: how goSSMS applies tuikit's widgets, grids, dialogs, clipboard, toolbars, mouse, async |
| `docs/db-rules.md` | Permission gating, emitted T-SQL, Object Explorer filters, query execution |
| `docs/testing.md` | What counts as verification: tmux and live-server harnesses, `gosmotest_fixtures_test.go` rules |
| `docs/cli.md` | The command-line contract: syntax, output formats, exit codes, safety classes |
| `docs/policy-management.md` | Policy Management: what SSMS 22 shows and emits, where goSSMS departs from it, and the server and policy-file rules behind it |
| `ARCHITECTURE.md` | Package map, layering, data flow, threading, and the long-form *why* behind each idiom |
| tuikit's `README.md` / `ARCHITECTURE.md` (`~/go/tuikit`) | Everything inside the library: package map, design principles, the gesture protocol, library-level widget and dialog rules |
| `docs/open-threads.md` | Open work only: bugs, things that could be built, release blockers |
| `docs/unverified.md` | Built but never proven against a live system |
| `docs/decisions.md` | Settled decisions and exclusions — the "do not re-raise" record |

`README.md` is user-facing and owns features; the F1 help dialog
(`internal/tui/help_dialog.go`) is the keyboard reference.

## How a query runs

1. **`internal/db`** (`connection.go`) owns connection *lifetime*.
   `Connect(ctx, opts, role)` maps `config.Connection` onto
   `gosmo.ConnectionOptions` in `toGosmoOptions` — the Connect dialog's masked
   preview (`BuildConnectionString`) goes through it too, so the preview is the
   DSN dialled — and returns a `ServerConn` wrapping a `gosmo.Server`. `Role`
   sets `program_name` (`goSSMS`, `goSSMS - Query`, `goSSMS - Activity
   Monitor`). Only `RoleExplorer` probes the server-scope capability set; the
   other roles never read it. The lifetime itself is gosmo's:
   `ServerConn.Close()` closes the `gosmo.Server`, which cancels
   `Server.Context()` and, with it, every statement gosmo has in flight on that
   pool — closing the `*sql.DB` alone does not stop one, and its session would
   stay on the server. `sc.Server.Context()` is the parent of every background
   load on the connection; a statement run on `Server.DB()` directly (a query
   session) is bounded only by the context it is given, so it must derive from
   it too. The login the connection authenticated as is
   `sc.Server.Info().Login`, read with the server's info at connect.
2. **`internal/query`** (`executor.go`, `session.go`) owns *execution*. A query
   window runs on a **`Session`**: one `*sql.Conn` from `gosmo.AcquireConn` (up
   to 3 attempts on transient liveness failures, linear backoff) held for the
   panel's lifetime, so temp tables, SET options, `USE` and open transactions
   persist between runs, as in SSMS. Package-level `Execute` checks out a
   pooled connection per call — which database/sql resets on next checkout —
   so it suits one-shot callers only (Activity Monitor's procedure tab). Both
   share `runScript`: optional `SET STATISTICS XML`/`SHOWPLAN_XML` (plan capture
   and row sinks are Session-only, so reached only from a `Session`),
   `GO`-splitting via `sqltext.SplitBatches`
   (`internal/sqltext/split.go`), `runBatch` per batch, all into one
   `Result` (result sets, messages, plan XML; for a Session also `DB_NAME()`,
   `@@TRANCOUNT` — read even after a cancel — and whether the session was
   lost). `Session.Close` *discards* the connection: pooled, an open
   transaction would sit idle holding locks.
3. **The message stream** (`sqlexp`): result sets and messages interleave on
   one connection and `runBatch` walks them together. A speculative extra
   `rows.Next()` consumes the return message and the grid comes up empty —
   verify against a live server.
4. **`internal/showplan`** only *parses* (no TUI, no DB — testable from a
   file): `ParseAll` builds one navigable `Plan`, rendered by
   `internal/tui/planview` as Plan/Tree/XML/Summary views.

Query execution and database-context changes share `QueryPanel.launchSession`
(`query_panel_exec.go`): executor on a background goroutine, `Result` back via
`postAndWake`. IntelliSense and
catalog reads use the `ServerConn` pool, never the session, so they never
queue behind a query. A lost session closes the panel's connection (Query >
Reconnect opens a new one; with Options' auto-reconnect a run or a Query menu
Commit/Rollback dials one at once, `QueryPanel.reconnectLost`, but a close or
quit never does); closing, reconnecting or quitting with
`@@TRANCOUNT > 0` asks to commit first (`confirmOpenTransactions`). A run whose
state read failed leaves the count *unknown* (`QueryPanel.tranUnknown`), never
the stale one: the prompt re-reads it (`Session.ReadState`, the script is never
re-run) and asks conservatively if the session still won't say. The same count
is the header's and tab list's `TRAN n` / `TRAN ?` mark (`tranMark`), and Query >
Commit/Rollback Transaction (`settleTransactions`) act on it. There the session
goes on, so a rollback is confirmed by a state read too (`endTransactions` with
a nil `then`).

## How a CLI call runs

`gossms <command> …` (`internal/cli`, contract `docs/cli.md`) is one process,
one command, one exit code. `cli.Main` (`cli.go`) owns the order; a handler
(`internal/cli/cmd`) only builds an `output.Result`.

1. **Parse.** `args.Parse` over the tree (`tree.go`, data in
   `internal/cli/spec`) gives an `Invocation`: typed option values, which
   were given, and the process's stdin/env/file reader. A usage error is
   rendered in the `-o` format scanned before parsing.
2. **Output first.** `renderOptions` (`render.go`) reads the global output
   options, and `output.NewSink` is made **before the handler runs**, so an
   `--out-file` that cannot be written fails before anything connects. The
   Sink is the handler's `query.TypedRowSink`: it keeps the first `--max-rows`
   cells per set (copied — the executor reuses its slices), counts the rest,
   and streams `jsonl` lines or file rows as they arrive.
3. **Classify and check, offline.** `query run` reads the script
   (`readSQL`), classifies it (`safety.Classify`) and checks it
   (`safety.Check`) against `--allow` and the profile's ceiling, read from
   the profile alone — a refusal (exit 7) needs no password and no server.
   `--param` wraps the checked script in `sp_executesql` (`cmd/param.go`);
   the class is the script's, not the wrapper's.
4. **Connect.** `connect.Resolve` (profile + overrides + password source) and
   `connect.Open` dial as `db.RoleCLI` (`program_name` `goSSMS - CLI`);
   `Deps.OpenSession` opens one `query.Session` — the query window's type —
   for the whole script. Both are closed on return; `Session.Close` discards
   the connection, so a still-open transaction is rolled back by the server.
5. **Run.** Setup batches (`SET STATISTICS`, `SET XACT_ABORT ON; BEGIN
   TRANSACTION`) via `Execute`, then `ExecuteToSink(script, inv.Sink,
   WithoutSinkNotices, WithStopOnError)` under `--timeout`'s context.
   `collect` turns the executor's messages into envelope errors (structured
   `SQLError`), messages and `rowsAffected`; `endTransaction` commits or rolls
   back by outcome and `@@TRANCOUNT`.
6. **Finish.** Main stamps command and duration, turns a cancelled context
   into `CANCELLED` (130) whatever the handler returned, replays sets a
   handler built itself through the same Sink (`Sink.Add`), commits or
   discards the `--out-file` (`Sink.Finish`), renders, and exits with the
   first error's code (`output.ExitCodes`).

Ctrl+C cancels the one context every step derives from
(`signal.NotifyContext`); the first only, so a second kills the process.

## Threading model

**All UI and widget state belongs to the UI goroutine** (the one in
`App.Run()`). `tuikit` does no locking, so touching a widget off it is a data
race. Background work has one shape:

- **Context**: derive from `sc.Server.Context()`, never
  `context.Background()` — including a dial that clones an existing connection
  (`connectForQueryPanel`, `connectForActivityMonitor`, `amProcTab.activate`),
  so disconnect cancels a reconnect in flight. The Connect dialog's first dial
  is the one exception (no `ServerConn` yet; `connect_dialog.go` says so). For
  cancellable user-visible work use `App.tasks.Start(parent, label)` (tuikit's
  `loop.Tasks`): a `*Task` plus derived context, listed in Background Tasks
  with a Cancel button.
- **Work** off-thread, touching nothing the UI owns.
- **Report** with **`App.postAndWake(fn)`** — `fn` runs on the UI goroutine.
  `App.tasks.Progress`/`Done` wrap it.
- **Start** with **`App.safego(what, fn)`**.
  An unrecovered background panic kills the process before `screen.Fini()`
  restores the terminal — trace and unsaved query text lost. go-mssqldb
  panics outright on an unknown column type ID, so this is not theoretical.
- **Supersede** with **`latest`** (`latest.go`) when a newer request replaces
  this one — § Latest-only loads: latest.

A panic on the UI goroutine itself is not recovered in place: `cmd/gossms/main.go`'s
`run` catches it after `Fini`, logs it, and calls **`App.EmergencySave`**
(`emergency_save.go`), writing every dirty query panel to
`<config dir>/recovered/<time>-<title>.<sql|xml|json|txt>` and printing the paths. Resuming
the loop was rejected — half-mutated state is worse than a clean exit with the
text saved. SIGHUP/SIGTERM take the same save via **`App.SaveOnSignal`**
(relayed by `cmd/gossms`'s `watchTermSignals`) as a `postAndWake` callback that
then quits; if the loop doesn't answer within 2 s the signal goroutine saves
anyway (a racy read beats losing text). Logged, never printed — after SIGHUP
there is no terminal.

`Run()`'s loop: clear `wake.sent`, drain queued callbacks, sync the dialog
stack, handle one event, re-sync, draw.

## Package map

`internal/tui` is a flat package, so every file is listed. `planview`,
`sqlparse`, `dashboard`, `fabricdw` and `gate` are summarized by directory — see their
package comments. tuikit is a module of its own; its `README.md` maps it.

`planview`, `sqlparse` and `dashboard` are leaves (only `tuikit` + stdlib,
never `tui`); `dashboard` also lets `cmd/amdemo` draw the panel's dashboards
without the whole app. `gate` is not a leaf — it imports `internal/db` and
`gosmo` (it answers "what has this connection been probed to allow") and
`tuikit/controls` (`gate.Item` wraps a `controls.MenuItem`) — but never `tui`
or `App`. See § Why the permission gate is its own package.

```
gossms/
├── cmd/
│   ├── gossms/               # main entry point; selectMode: no argument → the TUI (only with stdin and stdout on a terminal), --version/-version/-v → the version block, any other argument → internal/cli (docs/cli.md § Modes)
│   ├── plandemo/             # dev harness: hosts planview.PlanView full-screen against a plan file, or -live replays a recorded Live Query Statistics run (not part of the release build)
│   └── amdemo/               # dev harness: hosts the Activity Monitor dashboards full-screen against deterministic mock data (not part of the release build)
├── packaging/linux/         # gossms.desktop launcher; the release job ships it with docs/ico/linux's hicolor icons in the Linux archives, the Homebrew formula and the .deb
├── internal/
│   ├── config/              # saved connections (JSON, in $XDG_CONFIG_HOME/gossms/); profile.go: a profile is a saved connection named in the TUI (Profile, MaxAllow; SetProfile, ProfileByName) and LoadReadOnly, the command line's load that writes nothing; tracked.go is the Query Store panel's pinned-query sets, its own file beside config.json; address.go is the one address fold (DialPort, ResolveServer, InstanceKey, ConnectionAddress, Connection.IdentityKey) that peers, saved credentials, tracked queries and the per-identity IntelliSense and OE-filter caches key by
│   ├── db/                  # gosmo connection wrapper: config.Connection → gosmo.ConnectionOptions (toGosmoOptions), per-role application name, masked preview
│   │                        #   peer.go: cached connections to other instances (Always On: read the group from its primary), reached with that instance's own saved credentials
│   │                        #   capabilities.go: the connect-time capability probe (what this login may do) + the lazy per-database one, cached on ServerConn (a server Refresh clears all database answers; a database or database-folder Refresh, a Details state/access recheck, or an Apply that changed that database's rights (tui rights_written.go) evicts single answers)
│   │                        #   flight.go: the keyed single-flight both share (a probe or dial in progress; later callers wait on it)
│   │                        #   entra.go: the process-wide gosmo.EntraCache every Entra connection shares, the device-code prompt hook, and the sign-in phase (SignIn) run before the dial
│   ├── fabricdw/            # Fabric Warehouse Query Insights and read-only blocking: UTC windows, snapshots, numeric formatting, warehouse-scoped SQL reads and source aggregation; sql/ embeds the Fabric blocking batches; gosmo + stdlib, no db wrapper or TUI dependency
│   ├── activity/            # Activity Monitor collection over gosmo's DMV readings (Source): cntr_type decode, wait categories, 30-minute store, collector goroutines, Poller for a feed whose source is already aggregated, and the Block/Sessions helper procedures — no TUI imports, no DMV SQL of its own
│   │                        #   proc.go: helper-procedure lookup/install shared by the Block and Sessions tabs; block.go: sp_block; whoisactive.go + whoisactive.sql: the embedded GPL-3.0 sp_WhoIsActive
│   │                        #   tempdb.go + tempdb_collector.go: tempdb space/file/session usage on its own slower cadence
│   ├── query/               # SSMS-style script executor: GO batches (split by internal/sqltext, the editor's own rule), result sets, message stream, plan capture
│   │                        #   arena.go: chunk-packed cell storage for a retained result set; coltype.go: SSMS-style declared type names; cells.go: each type's cell text as SSMS's grid shows it; cellparse.go: the inverse for a bulk load — NewCellParser reads a cell's date/time and binary text (refusing fractional digits the column would round) and hands every value to gosmo's BulkColumn.Converter, which owns the range, scale, length and code-page checks
│   │                        #   for the command line, structured halves of the messages (Message.SQL, Message.RowsAffected), TypedRowSink, WithStopOnError, WithoutSinkNotices
│   ├── showplan/            # parses ShowPlanXML (estimated/actual) into a navigable operator tree; compare.go pairs two plans of one query (Compare Showplan); cut_short.go finds the operators a merge join above may have stopped reading (the CLI's misestimate); live.go merges per-thread query-profile rows into Live Query Statistics counters and progress. No TUI/DB deps
│   ├── dataload/            # a file's rows into a table by bulk copy, and an export's SELECT; shared by the CLI's data commands and the TUI's Import Data / Export Data. file.go: .csv/.tsv over export.RecordReader (one set per file); jsonl.go: gossms's .jsonl and whether it is whole; options.go: another program's delimiter, encoding, no header (never guessed but for a BOM); plan.go: file columns onto the table's (computed/rowversion/generated skipped), query.NewCellParser per column, so a bad cell names its file line; sample.go: the first rows; load.go: the TUI's load (the CLI drives its own); select.go: WHERE/ORDER BY fragments and the one-read check
│   ├── scripting/           # Script As without a screen: per object family (Family), the verbs it offers in SSMS order and each one's generator over gosmo's Scripter/ServerScripter (USE prefix except on a database, DefaultScriptOptions), the system-object and Azure refusals (Offered, AzureRefuses), Collect (a gosmo write under WithScript). Shared by Object Explorer's Script as and the command line's script commands, so both script an object alike. gosmo + stdlib only (TestNoTUIImports)
│   ├── xevent/              # Extended Events viewer's event store: bounded ring, column registry, ring_buffer dedupe, the client-side filter expression, grouping and aggregation. No TUI/DB deps
│   ├── deadlock/            # system_health's xml_deadlock_report events: the read (event_file, else ring_buffer), decode, database names, one-row summary; shared by the CLI's `monitor deadlocks` and the TUI's Deadlocks viewer. gosmo + stdlib only
│   ├── format/              # Edit > Format Document's engine: Language (what a query panel's text is written in; picks its highlighter, and by extension only, never content), the per-language Style registry, the SQL Standard style (sql*.go: a layout pass over sqltext's tokens with a block/paren frame stack, not a parser; statements it has no rules for keep their line breaks), JSON and XML delegated to gokit/format (whose Options, SyntaxError and ErrGuard it re-exports), and the SQL token-equivalence guard every SQL result passes. Pure text, stdlib + gokit + internal/sqltext only
│   ├── version/             # gossms's own version metadata (mirrors gosmo/version); overridable via -ldflags -X; Fields is the one ordered list `gossms --version`, `gossms version` and Help > About print; channel.go tells a Homebrew, APT or Store install from a release archive by the executable's path
│   ├── cli/                 # the command line (`gossms <command> …`; contract: docs/cli.md): Main parses, dispatches, renders and maps the outcome to an exit code; tree.go is the command tree, help.go the generated help and the `agent guide` (its `-p` environment section runs `agent context`'s handler)/`agent schema`/`help -o json` dispatch. Never imports tui, tcell or a tuikit package — see § Why split this way
│   │   ├── spec/                # the command tree as data: Command, Arg, Option, Class, Handler, Invocation. Parser, help, agent guide and agent schema read it — one source
│   │   ├── agent/               # self-description for AI agents: schema.go builds `agent schema`'s catalog (also `help -o json`) from spec + output.ExitCodes + output.Formats; guide.go builds `agent guide` — rules and prose hand-written in guide/*.md (go:embed), command index, exit codes and group topics generated — and plain.go strips its markdown for `-o text`; Environment renders `agent context`'s answer as the guide's last section; Main prints both outside the envelope
│   │   ├── args/                # the parser over spec: options, response files, did-you-mean; no I/O (ReadFile/Getenv injected)
│   │   ├── connect/             # a command line → a connection: the connection options, profile + overrides + password sources (Resolve; drops a saved password an override would redirect), the dial as db.RoleCLI and its failure → exit code (Open, Classify)
│   │   ├── audit/               # the audit log: one JSON line per call above read or refused (Logged), args rebuilt from the parse with spec.Option.Audit's hash/omit marks applied (Args), Check before a change, Append under fileutil.WithLock; audit.jsonl beside config.json, 0600
│   │   ├── safety/              # the T-SQL statement classifier (Classify: read|write|ddl|admin per statement, fails closed) over internal/sqltext, its flags, and Check: the refusals of a run (class vs --allow and the ceiling — Policy.Refuse, which a writing command's gate shares —, mode options, what a transaction or --max-rows-affected cannot hold); destructive.go is Destructive, the whole-table UPDATE/DELETE, TRUNCATE and DROP the query window asks about (the TUI's only import from cli), apart from the classes
│   │   ├── clitest/             # test support only: gosmo's catalog reads as positional gosmotest rows (DatabaseRow, ObjectInfoRow, TableRow, ViewRow, ColumnRow, IndexRow, ParameterRow, StatisticRow, and the security reads' LoginRow, RoleRow, UserRow, PermissionRow, …, and maint's DatabaseOf, BackupHeaderSet, BackupInfoRows, DatabaseFragmentationRow, …), and the storage, size, access, error-log and capability reads' DatabaseFileRow, MasterFileRow, FileVolumeRow, SpaceReportRow, LogSpaceRow, TableSizeRow, DatabaseAccessRow, ErrorLogEntryRow, ServerCapabilityRows, …), shared by the cli and cmd test packages' gosmotest servers; and CheckNoEqualFold, the cmd and safety packages' strings.EqualFold guard
│   │   ├── cmd/                 # the command handlers, one file per group; Deps injects the config load, the dial and the query session; every handler reads and writes through the connection's gosmo Server
│   │   │   ├── common.go            # what the discovery commands share: the connection options, connectServer and connectDatabase (the connection, and its database read from the catalog), resolveObject (one-part names across schemas, NOT_FOUND's did-you-mean), readError (a read's failure → exit code and hint)
│   │   │   ├── objectname.go        # parseObjectName: an <object> argument → schema and name over the T-SQL lexer (brackets keep their dots); a three-part name only for the connection's database
│   │   │   ├── profile.go           # profile list/show/test
│   │   │   ├── db.go                # db list (sizes from sys.master_files, system databases opt-in) / db info (catalog fields, SET options, space used — each part degrading to a warning)
│   │   │   ├── db_storage.go        # the storage commands' shared layer: --unit (column suffix and cell text; figures filtered in exact KB), <name>-xor---all, the --all walker (state, then HAS_DBACCESS → readable or why not), the fixed-threshold file and log-reuse warnings
│   │   │   ├── db_files.go          # db files: one row per file (--type/--filegroup/--max-free-pct/--sort-by), its volume from FileVolumes, growth and max-size text
│   │   │   ├── db_space.go          # db space / db log-usage: SpaceReport and LogSpace per database (one or --all), log usage denied → exit 9
│   │   │   ├── db_settings.go       # db scoped-config list/get (read) / set (admin): gosmo DatabaseScopedConfigs inside a readable database (db table-sizes' rules), the name check (exit 8), the value checked by the option's sql_variant type (1/0 sent as ON/OFF), SetDatabaseScopedConfig through the write layer, before/after from a second read; db set (admin): D8's key table → SetDatabaseOption / SetRecoveryModel / SetCompatibilityLevel / SetReadOnly / QueryStore SetOptions, one statement per key in order, --rollback-immediate behind --confirm, before/after from sys.databases read twice
│   │   │   ├── db_create.go         # db create / db drop (admin, D9): gosmo CreateDatabase (name taken → exit 2; --compat checked against the server; the dry run's record from model and the server collation) and Database.Drop through the write layer; drop behind --confirm (before connecting), refused before sending for a system or distribution database, the connection's own (exit 2), an availability-group member (AvailabilityGroups → Databases, HADR only) and a database with snapshots (SnapshotsOf); the record (size, last full backup from LastBackups) read first; Msg 3702/3709/3752 → BLOCKED with the way past
│   │   │   ├── db_table_sizes.go    # db table-sizes: gosmo TableSizes (sp_spaceused's per-object arithmetic, two round trips), --schema/--sort-by/--top applied in Go, a memory-optimized table's sizes NULL
│   │   │   ├── server_info.go       # server info (ServerInfo + StartTime + ProcessorInfo; the DMV fields null with one warning without VIEW SERVER STATE; serverFields, the facts agent context shares) / server memory (MemoryStats, counters, top clerks, min/max; exit 9 without VIEW SERVER STATE)
│   │   │   ├── server_config.go     # server config list/get/set/reset: one Configurations read, the alias table and name resolution (alias, then exact name, ignoring case; exit 8 with substring matches), --name/--advanced/--non-default (configured vs gosmo's Default), the missing-default warning, get's CPU/memory context record; set/reset (admin): value parsing with unit suffixes, the range check, D10's risk blocks, one ApplyConfiguration batch through the write layer, a second read for the change set
│   │   │   ├── server_traceflag.go  # server traceflag list (read) / on / off (admin): gosmo TraceFlags before and after, SetTraceFlag per flag (always global) through the write layer; the not-taken warning (a startup-only flag is skipped with no error) and the restart note
│   │   │   ├── server_log.go        # server log: gosmo ReadLog (one file, filtered on the server; --lines a tail taken in Go), --since zoneless, a missing archive checked against EnumErrorLogs
│   │   │   ├── server.go            # server volumes: gosmo FileVolumes grouped per volume (mount point and label, else figures) with a file count, implausible figures left out, exit 9 without VIEW SERVER STATE
│   │   │   ├── object.go            # object list/search/definition: per-kind listing with the filter pushed to gosmo where it takes one, lookupObject (every one-object command's start), the module text as a verbatim field
│   │   │   ├── object_describe.go   # object describe: the dispatch on the object's type, its columns/keys/indexes/checks/triggers sets, hidden-definition and hidden-filter warnings
│   │   │   ├── object_dependencies.go # object dependencies: breadth-first walk over gosmo Dependencies/Dependents, a visited set per direction, self-edges dropped
│   │   │   ├── object_indexes.go    # object indexes (structure, usage, --fragmentation) / object stats (statistics with their properties, NULL where unread)
│   │   │   ├── security.go          # security logins/users/roles list, role-members, permissions (all read): gosmo Logins/Users/Roles in the server's order; --scope database|server (not --server, the connection option); permissions resolves the principal first (user then role, or login then server role; a miss hints the other scope or the user a login maps to), memberOf from the role lists, explicit = PermissionsForPrincipal + ColumnPermissionsForPrincipal or ServerPermissions filtered, --effective = fn_my_permissions under EXECUTE AS (a role → exit 2 before it; Msg 15517/15406 → exit 9)
│   │   │   ├── security_permissions.go # security grant/deny/revoke (all admin, no --confirm; the security write commands' list): --on parsed before connecting (SERVER, DATABASE[::name], SCHEMA::, OBJECT:: or bare name, TYPE::, CERTIFICATE::), the object's class from its sys.objects type, the permission checked against the class's gosmo allowlist (exit 2), the principal resolved as permissions does (hints in the command's own scope words), one gosmo ApplyPermission (the database's, or the Server's for SERVER) per permission; the principal's entries on the securable read back, a change they do not show a warning (SQL Server ignores a grant to sa, dbo, the owner or oneself); Msg 15151/15247/4613 → exit 9, 4611 hints --cascade
│   │   │   ├── security_role_members.go # security role add-member/remove-member: role and member read first (missing → exit 8, hint naming the other scope), wasMember/isMember warnings, one gosmo AddMember/RemoveMember, read back
│   │   │   ├── job.go               # job list/show/history (read): gosmo Jobs/JobByName/Steps/Schedules/SearchJobHistory; msdb's zoneless times kept as the server's wall clock, a zoned --since/--failed-since converted through CurrentTime's zone; --failed-since from the run history, not LastRunOutcome
│   │   │   ├── job_change.go        # job set (enable/disable/rename in one Job.Alter, change set read back) and job delete (admin, --confirm; lists the schedules sp_delete_job takes with the job)
│   │   │   ├── job_create.go        # job create (admin): one step (T-SQL in the connection's database, CmdExec or PowerShell) and at most one schedule, three gosmo writes (CreateJob, AddStep, AddSchedule); the job read back, after a failure too, with a warning saying what was created
│   │   │   ├── job_start.go         # job start/stop (admin, no --confirm): the job read first (missing 8, already running 7, Agent stopped 11), --step by id or name, --wait polls JobByName every 2 s for a newer recorded run (TIMEOUT at the bound, Ctrl+C leaves the job running); a stop of an idle job is ok, stopped false
│   │   │   ├── maint_backup.go      # maint group; maint backup (admin, --confirm with --init only): gosmo Server.Backup through the write layer, STATS = 10 to log.Printf (stderr under --verbose), the default file in DefaultBackupPath (JoinServerPath, named by backupNow), refused before sending for tempdb/snapshots/log on SIMPLE/--compression without the edition/Azure SQL Database, the new set read back with BackupHeaders; backupError hints the server refusals (writeError reports the cause before Msg 3013); maint backup-history (read): BackupHistory per database, or LastBackups for --last (one row per database × type, warnings for no full / no log backup)
│   │   │   ├── maint_restore.go     # maint restore (admin): the media read first (BackupHeaders; a failed read reports its cause, mediaReadError), one set (--file-number, required on media holding several), --verify-only = Server.VerifyBackup only; else BackupFileList, the files placed by --with-move / --move-to-default (gosmo RestoreRelocation + FromHeader) / the existing target's own paths / the recorded ones, a path another database holds (InstanceFiles) BLOCKED; --confirm over an existing database (not a log/diff onto RESTORING), system databases, AG members refused; Server.Restore, state read back; restoreError hints the server refusals
│   │   │   ├── maint_checkdb.go     # maint checkdb (admin, no repair option): Database.CheckDB through the write layer (dry run = the DBCC statement); the TABLERESULTS rows less the 8990/8989 summaries as set errors, allocationErrors/consistencyErrors parsed from 8989, minimumRepair the heaviest repair_level; corruption is STATUS ok with a warning; 7983 → PERMISSION_DENIED (gosmo's refusal table)
│   │   │   ├── maint_index.go       # maint index-fragmentation (read: Catalog.DatabaseFragmentation, suggestion by Microsoft's 5/30 % guideline), index-rebuild and update-stats (ddl): connectTableOrView (gate, then the object resolved as a table or view in -d), one index or ALTER INDEX ALL, --online refused before sending where ServerInfo.SupportsOnlineIndexOperations is false, LIMITED fragmentation before/after; UPDATE STATISTICS with gosmo StatisticsUpdateOptions (zero = the server's sample) or --all = sp_updatestats; deniedOnResolved reads 1088/15247 on an object just read as PERMISSION_DENIED
│   │   │   ├── agent.go             # agent context: server, login, ceiling, databases (HAS_DBACCESS), the permissions the login lacks mapped to the commands they break (permissionNeeds), profiles; agent guide -p runs the same handler
│   │   │   ├── write.go             # the shared write layer: --allow/--dry-run (writeOptions, the writing commands' own), gate (the command's Class vs --allow and the ceiling, BLOCKED before any dial), connectGated (gate + dial; the command then writes through gosmo directly), applyWrite (--dry-run under gosmo.WithScript → dryRun + verbatim tsql fields), writeError
│   │   │   ├── query.go             # query classify/run/parse: readScriptInput (script, --param wrap, classification), the offline check, the mode-option refusal (refuseModeWords), the run (runScript, shared with plan actual), transactions, SQL errors → envelope
│   │   │   ├── query_input.go       # the SQL input options every query command takes (--sql, --file, --sql-base64) and readSQL: exactly one source, a file or stdin bounded, UTF-8 or UTF-16 by its byte-order mark (gokit/textenc; a lossy decode refused), the audit hash
│   │   │   ├── plan.go              # plan estimated: query parse's shape under SHOWPLAN_XML (no --allow, mode options refused, no --param); plan actual: query run's runScript under STATISTICS XML with a counting sink (result_sets), STATISTICS XML in the script refused; the plan parsed by internal/showplan into summary sets (statements, operators ranked by Plan.Rank, missing_indexes, warnings), a preorder tree set or the verbatim XML; --plan-file as the TUI's Save Execution Plan As writes it
│   │   │   ├── script.go            # script object / script db: a sys.objects type → internal/scripting family, --as checked against the family's verbs, the text as a verbatim field (internal/scripting over the resolved database's gosmo Server, its tests over gosmotest), --script-file as the TUI's Script As ▸ File... writes it; gosmo's ErrDefinitionHidden → exit 9, an encrypted module → 11
│   │   │   ├── data.go              # data top / sample / count: the table or view resolved as object describe does, one SELECT composed (* or --columns matched to the catalog's columns, --where/--order-by spliced each ending at a line break) and checked as one read SELECT (safety.Classify, no ';', one batch; BLOCKED before connecting), run on a query session to the sink (top; sample = top ORDER BY NEWID()) or into a record (count); --approximate = the table's gosmo RowCount
│   │   │   ├── data_profile.go      # data profile: the aggregates each column's type admits (profileAggFor, an alias type by its base type; bit via tinyint, LEN for strings, DATALENGTH for binary, none for xml/text/CLR/encrypted), one aggregate SELECT per 100 columns pivoted into set columns, --top-values one GROUP BY per column into set top_values
│   │   │   ├── data_export.go       # data export: --out-file required; an object's SELECT * (data.go's selectRows, no TOP) or a T-SQL script run as query run's runScript held at read, every row to the sink's --out-file
│   │   │   ├── data_import.go       # data import: the gate (write; ddl and --confirm with --truncate-first), --in-file and stdin, the answers over internal/dataload's plan and rows, dry run, Database.BulkInsert with KEEPNULLS, refusals mapped (1088 / 5304 → exit 9)
│   │   │   └── param.go             # query run --param: name/type checked against closed forms, the script wrapped in sp_executesql
│   │   └── output/              # the result envelope (Result), the error model and exit-code table (ExitCodes), the Sink (rows kept, streamed or sent to --out-file) and one renderer per --output format (text, json, jsonl, csv, tsv, markdown); the --max-output-bytes cap
│   │
│   ├── sqltext/             # The one T-SQL lexer (Next) and the rules built on it, shared by the editor (tui/sqledit), internal/query and sqlparse: the "GO" separator line rule, SplitBatches, StatementAt (Ctrl+Enter's statement select) and its leader rule for a caller's own tokens (StatementCutter, Format Document's SQL layout), the statement-verb sets; kind.go's ExportKind, a SQL Server type's gokit export.Kind (Export Results, the command line's json/jsonl/csv/tsv); standard library + gokit only
│   │
│   └── tui/                  # goSSMS application layer (built on tuikit)
│       ├── dashboard/            # Activity Monitor metric views; History/Sample/TempDB/Waits declare native ChartSections, Instance retains its specialized arrangement; no App, no connection
│       ├── fabricdw/             # Fabric monitor UI: view/state, blocking-chain result rows, pool and refresh controls, source-bucket pin resolution, peak-preserving fitting and visibility-bound load animation; imports internal/fabricdw and dashboard, never App or internal/db
│       ├── gate/                 # the permission gate: gate.RightsAllow — the right(s) each action needs (server-, database-, schema- or object-scoped), the object/column/schema DENY asked first, and the fail-open rule that withholds a menu/toolbar/context item only on a measured "no". The banner's check and the menus' gate are this one function
│       ├── planview/             # parsed-plan UI: native TabGroup hosts shared Plan/Tree operators, XML editor and Summary grid
│       ├── sqlparse/             # T-SQL token stream (over sqltext.Next) + statement-scope scanner behind IntelliSense: flat FROM/clause scan, ScopeAt's Query tree (CTEs, derived tables, sub-SELECTs, PIVOT, rowset functions' WITH lists) and ScanBindings' batch-wide temp-table/table-variable declarations, ScanVariables' variables and routine parameters above the cursor, ProcedureCallAt's EXEC argument list and CallPlaceAt's argument value and WITH options, InsertColumnsAt's INSERT column list, OutputAt's OUTPUT clause and the names it can qualify with, DDLAt's place in a CREATE, ALTER or DROP (ddl.go), SettingAt's place in a SET or ALTER DATABASE ... SET (setting.go), OptionListAt's place inside a DDL option list's parentheses (option_list.go), TableHintsAt's inside a table's hints (table_hint.go), TriggerEventsAt's in a trigger's events (trigger_events.go), ReturnValueAt's scalar-function RETURN value, OrderNamesAt's select-list names an ORDER BY item can be (order_by.go), StarAt and NamesCertain's check of a select list against its text, TableNames' whole-script list of the tables it needs, with CarryTempBindings handing temp tables on across GO. Functions over runes; no App, no connection — pure but for its two caches, PrefixCache (prefix_cache.go: the completion prefix scan) and BatchCache (batch_cache.go: the batch-wide binding scan and the temp tables carried into it), each making a per-keystroke scan incremental and owned by the QueryPanel that calls it
│       ├── sqledit/              # what makes a tuikit editor.Editor a T-SQL editor, through its generic hooks: Highlighter and LineState (one line-state cache per Document, editor.LineStateAt), SelectStatementAtCursor (Ctrl+Enter, over sqltext.StatementAt), IndentRule (SetIndentRule), PairAt (SetPairFinder: the parenthesis or BEGIN/CASE/END at the caret and its partner), CallNameAt (the called function under the pointer, for the hover hint), Configure (completion word rules: SetWordStart/SetCompletionTrigger; TabData, the literals whose tabs are kept: SetTabExpansion)
│       │
│       │  ── App core ──
│       ├── app.go                # root App orchestrator, event loop, SQL Server object tree fetch
│       ├── app_dialogs.go        # every dialog App owns, built and registered in App.modals on first use: dialogOf (one slot per type), builtDialog, one accessor per dialog
│       ├── app_events.go         # key/mouse dispatch, resize/redraw, top-level event loop plumbing
│       ├── status_menu.go        # contextual numbered footer actions, live gates and typed Details targets
│       ├── app_focus.go          # which half has the keyboard (PanelManager.Focused()): Explorer/panels focus, Ctrl+Tab cycle, next/prev/jump panel with focus-visual resync
│       ├── app_connections.go    # connect/disconnect lifecycle, saved-connection bookkeeping, activeServerConn/selectedServerConn helpers
│       ├── app_peer_creds.go     # App's db.PeerCredentials answer: which saved connection to reach a given instance with
│       ├── app_explorer_data.go  # background fetch orchestration, context-menu assembly (nodeMenuItems + insertBeforeRefresh), Script object, View Dependencies, Take Offline/Bring Online/Restore With Recovery task consumer
│       ├── app_panel_actions.go  # opening panels and files: new query panel, open a .sql or .sqlplan, save a plan back out
│       ├── app_panel_close.go    # closing a panel and quitting: Disposable release, the open-transaction commit prompt, the unsaved-query prompts quit walks, activeQueryPanel/withQueryPanel
│       ├── app_saves.go          # config.json and tracked_queries.json saves off the UI goroutine: saveConfig (Config.BeginSave → SaveJob.Run on safegoRepair → EndSave, one job at a time, later asks queued behind it), saveTracked, and FlushSaves, which cmd/gossms calls after Run returns so a save still out at quit is not lost
│       ├── emergency_save.go     # App.EmergencySave / SaveOnSignal: after a UI-goroutine panic or on SIGHUP/SIGTERM, writes every dirty query panel to <config dir>/recovered/
│       ├── file_stamp.go         # fileStamp: a query file's size and mtime as last read or written, for Save's changed-on-disk question
│       ├── app_query_actions.go  # what the toolbar and Query menu do to the active query panel: execute/cancel, estimated + actual plan, reconnect, results mode, save its text
│       ├── app_show_panels.go    # opens the non-query panels: Object Explorer Details, query list, Activity Monitor, Log Viewer, Query Store — reusing one already open for the same target
│       ├── app_show_properties.go # one entry point per Properties and per New dialog, taking the connection and the names its page needs
│       ├── progress_job.go       # progressJob + App.runWithProgress: one long write run behind dialogs.ProgressDialog (its Run holds the lifecycle; the context's parent, timeout and refusal text stay here), from the answered confirmation until the server comes back; reveal delay, cancellation, and the reasons an uninterruptible job greys Cancel
│       ├── dialog_stack.go       # Dialog (= dialogs.Dialog); App.modals, a tuikit dialogs.Stack, hosts every modal dialog
│       ├── menu.go               # top menu bar structure (File/Edit/View/Query/Tools/Help), context-gated via each MenuItem's Enabled predicate, + About dialog
│       ├── toolbar.go            # icon-only quick-action toolbar sharing the menu bar's row, same Enabled-predicate gating
│       ├── tree_node.go          # NodeType enum, nodeData
│       ├── tree_node_kinds.go    # nodeKinds: one row per NodeType — folder/leaf/expandable, display name, Emoji and Symbols glyphs — behind isContainerNode, hasChildren, nodeTypeName
│       ├── tree_node_icons.go    # style-aware icon lookup (Emoji/Symbols/Portable/None): nodeIcon and its state substitutions (stopped session, publication kind) and dimmed
│       ├── object_explorer.go    # explorerNode (SQL Server data + loaders) over controls.TreeModel, which drives controls.TreeView
│       ├── explorer_loaders.go   # childLoader and nodeMenus registries (NodeType → fetch func, NodeType → menu builder) + shared loader helpers
│       ├── explorer_listings.go  # shared listing source/leases, tree gateway and write-refresh batching; completed data stays with Details owners
│       ├── explorer_listings_tables.go # verified Tables-family records, full folder shape and independent rich aggregate projection
│       ├── explorer_listings_modules.go # typed View/Procedure/Function records, dates, function types and fixed system folders
│       ├── explorer_listings_details.go # shared Details consumer lifetime and typed folder projections; Tables retain independent aggregates
│       ├── explorer_listings_databases.go # Databases folder records: subfolders, user databases (AG labels added to tree children only, within a budget); Details projections per engine (one sys.master_files size read, Fabric DW catalog columns)
│       ├── explorer_listings_users.go # Users folder records: one Database.Users read, projected as tree children and Details rows
│       ├── explorer_features.go  # local engine-support flags for Object Explorer folders, Details and menus; cached server metadata, separate from permissions and SQL syntax
│       ├── explorer_databases.go # loaders: server root, Databases/System Databases, one database's folders
│       ├── explorer_query_insights.go # Fabric-only Query Insights schema views and read-only TOP (100) previews through the query executor
│       ├── explorer_database_security.go # loaders and menus: a database's Security folder — Users, Roles (Database/Application), Schemas, Audit Specifications, Scoped Credentials, keys and certificates, Security Policies, Always Encrypted Keys
│       ├── explorer_objects.go   # loaders: Tables/Views/Procs/Functions/Triggers/Sequences/Synonyms + System Views/Procedures/Functions folders + table columns
│       ├── explorer_dependencies.go # Shared Used by folders for tables/views/procedures/functions, gosmo Dependents and read-only reference identities
│       ├── explorer_security.go  # loaders: server Security folder — Logins, Server Roles, Credentials, Audits, Server Audit Specifications
│       ├── explorer_storage.go   # loaders: a database's Storage folder — Partition Functions, Partition Schemes
│       ├── explorer_management.go # loaders: Server Objects folder (Backup Devices, Endpoints, Linked Servers, Server Triggers), Management folder, SQL Server Logs / Agent Error Logs file lists
│       ├── explorer_policy_management.go # Management > Policy Management (state in the label): Policies and Conditions with their System folders, Facets from gosmo's catalogue; Enable/Disable of a policy and of the whole feature; hidden on Azure
│       ├── explorer_ssis.go          # Integration Services Catalogs: SSISDB > folder > Projects > packages, and Environments; menus, delete/rename/move; ssisItem withholds changes from a SQL Server login
│       ├── explorer_resource_governor.go # loaders: Management > Resource Governor (state in the label), Resource Pools > pool > Workload Groups, External Resource Pools; the unsupported-edition and not-visible rows
│       ├── explorer_database_mail.go # Management > Database Mail: the leaf (state in the label, re-read in place on Refresh), its menu and Start/Stop; hidden on Azure SQL Database
│       ├── explorer_fulltext.go  # database > Storage: Full Text Catalogs, Full Text Stoplists, Search Property Lists (one "not installed" row in their place without the component); read-only menus, and the table menu's Full-Text index cascade
│       ├── explorer_replication.go # server > Replication (after Server Objects; hidden on Azure SQL Database): Local Publications ("[db]: pub", icon by kind, not-configured and not-visible rows) and Local Subscriptions; read-only menus (Properties open replication_props.go, Launch Replication Monitor replication_monitor_panel.go)
│       ├── explorer_xevents.go   # loaders + menus: Management > Extended Events > Sessions (a database's own folder on Azure SQL Database — xeScope), one node per event session (running/stopped glyph) and its targets; Start/Stop Session; Watch Live Data / View Target Data
│       ├── explorer_alwayson.go # loaders: Always On High Availability — Availability Groups, Replicas, Databases, Listeners; follows the primary via db.ServerConn.Peer
│       ├── explorer_programmability.go # loaders: Programmability > Types (five sub-folders), Assemblies, Rules, Defaults, Plan Guides
│       ├── explorer_external.go  # loaders: External Resources — External Data Sources, File Formats, Libraries (Libraries omitted before 2017)
│       ├── onelake_files.go      # Fabric DW: the Files node under External Data Sources (a SQL analytics endpoint's Lakehouse's own OneLake Files) — workspace name via Fabric REST, item type by probing OneLake, OPENROWSET path; hides Fabric's own data source; the workspace's Lakehouses via Fabric REST (paged, kept on the API host) for LOCATION completion
│       ├── explorer_service_broker.go # loaders: a database's Service Broker folder — Message Types, Contracts, Queues, Services, Routes, Remote Service Bindings, Broker Priorities (listed whether or not the broker is enabled)
│       ├── explorer_drag.go      # drag a tree node into a query editor as a quoted T-SQL identifier
│       ├── explorer_group_schema.go # Group by Schema: a groupedFolderTypes folder's loaded children regrouped under one NodeSchemaGroup per schema, locally (no query), losslessly on toggle (explorerNode.flat)
│       ├── explorer_filter.go    # per-folder filter model (SSMS Filter Settings): properties, operators, matching; applied in fetchChildren
│       ├── explorer_index_actions.go # an index node's Rebuild / Reorganize / Disable: state-dependent menu, gate on the parent, confirmation saying what a clustered index takes offline
│       ├── explorer_object_op_adapters.go # the op constructors and gosmo handle adapters (dropIn/renameIn/transferIn, Resource Governor, constraints) the objectOps table is built from
│       ├── explorer_object_ops.go # general Delete/Rename/Move to Schema: the per-NodeType drop/rename table
│       ├── explorer_object_menu.go # the Rename/Delete menu pair a node offers, and the schema/object name a gate question is scoped by
│       ├── explorer_object_rights.go # what permits Rename/Move/Delete per NodeType: the securable, principal, database- and server-scoped right tables
│       ├── explorer_object_actions.go # the flows themselves: confirmation (incl. the cascade checkbox), script-instead-of-run, the prompt, and the parent-folder refresh
│       ├── scripting.go          # Object Explorer's "Script <Noun> as ▸" cascade over internal/scripting: NodeType → family + noun, the verb labels, the read-right gate, and the three destinations
│       ├── database_security_script.go # database node's "Script Database Security": gosmo's ScriptDatabaseSecurity (owner, roles, users, schemas, memberships, permissions), read in the background and opened unexecuted
│       ├── generate_scripts_dialog.go   # database node's "Generate Scripts...": script-only sheet — General (schema, data or both; permissions; query window or file) and Objects (a checklist read when opened, everything ticked)
│       ├── generate_scripts_run.go # its run and a table's "Script Data as INSERT": a Background Task (progress, Cancel, no timeout) over scripting.WriteDatabase/WriteTableData, streamed to an atomic temp file or a size-capped query window; never executed
│       ├── export_data.go        # a table's or view's "Export Data" cascade: a Background Task streaming SELECT * to a file on its own session, in Export Results' formats or the command line's .jsonl; also the table menu's Import Data item
│       ├── export_data_dialog.go # its "Choose Rows and Columns...": WHERE, ORDER BY, the columns ticked, the format
│       ├── import_data_dialog.go # a table's "Import Data...": the file first, then General (delimiter, encoding, truncate, bulk options), Columns (what each file column loads into) and Preview; OK runs one dataload.Load
│       ├── system_principals.go  # which of the principals SQL Server creates for itself count as built-in (no Delete, no Rename)
│       ├── db_scan.go            # eachDatabase / onlineDatabases: the shared per-database fetch a page runs over every database it can query
│       ├── tasks.go              # background tasks: Task = loop.Task, wireTasks (App.tasks = tuikit loop.Tasks), the status/Tasks-dialog wording
│       ├── latest.go              # `latest`, an alias of tuikit's loop.Latest (the latest-only fetch lifecycle: supersede the run in flight, cancel it, drop its stale result) — see § Latest-only loads
│       ├── safego.go             # App.safego/safegoRepair and fanOut (the one bounded worker pool), delegates over tuikit's loop.Runner, plus reportPanic, its Report callback (log + status bar); every background goroutine runs under one (bar FlushSaves' exit-time waiter)
│       ├── prop_page_gate.go    # withRequires/withRequiresOn: attaches a gate.Right set to a propPage, the one tie between the gate package and the Properties dialogs
│       ├── edition_gate.go       # gateAzure: what the *engine edition* refuses, in the gate package's shape and composed outside it — the edition's note wins, since no permission gets a user past a statement the edition does not implement
│       ├── permission_display.go # capabilitySet + knownDenied: what a page renders when a value could not be read (N/A, never 0)
│       ├── permission_error.go   # names the right a refusal (classified by gosmo.ClassifyRefusal) wants, instead of the wrapped driver error
│       ├── dialog_common.go      # the goSSMS-specific part of the hand-rolled dialogs: the Backup/Restore progress button and keyboard, the discard-changes confirmation (the generic focus-ring helpers are tuikit's dialogs/focus_ring.go)
│       ├── text_encoding.go      # decodeTextFile/encodeTextFile — gokit/textenc's BOM-detected encoding plus the file's own line endings, so File > Save writes back what File > Open read
│       ├── database_list.go      # the one rule for which databases a dropdown offers: all of them when the name is resolved later, only backup-able ones when acted on now
│       ├── clipboard.go          # copy/cut/paste plumbing shared by editor and dialog text fields: target resolution (activeClipboardTarget) and the right-click menu; the traffic (newest-copy-wins, OSC 52 fallback, paste aimed once, bracketed paste) is tuikit's clipboard.Dispatcher, built by App.clip
│       │
│       │  ── Query panel & IntelliSense ──
│       ├── query_panel.go        # QueryPanel state/layout, implements layout.Panel
│       ├── format_document.go    # Edit > Format Document (Alt+Shift+F): the active query panel's text, or its selection's whole lines, through internal/format in the panel's language, as one undo step; failures leave the text and say why
│       ├── query_panel_draw.go   # editor/results composition and status data; TabGroup draws its actual child/footer
│       ├── query_panel_input.go  # QueryPanel HandleKey/HandleMouse, incl. the results-side drag zones
│       ├── query_panel_exec.go   # Execute/Execute Selection/Cancel, plan-capture wiring
│       ├── query_panel_destructive.go # confirmDestructive: the question before a run (option, off by default) over safety.Destructive
│       ├── query_panel_names.go  # unknown table names underlined (option, off by default): sqlparse.TableNames read after a pause in typing, checked on Draw against the inventories already loaded
│       ├── query_panel_database.go # Use Database for the active query session: Object Explorer's action (matching its connection identity) and the header picker (the shared database directory)
│       ├── query_panel_tabs.go   # persistent TabGroup bindings for shared Grid/Text results, Messages and PlanView
│       ├── query_panel_plan.go   # Estimated/Actual Execution Plan tabs, backed by planview.PlanView
│       ├── query_panel_live.go   # Live Query Statistics: the toggle's run, DMV poller, live tab → actual plan
│       ├── query_panel_export.go # Results To File (Text/Grid/File modes); Export Results (CSV/TSV/JSON/XML of the active set, grid menus and File menu)
│       ├── query_panel_copy_as.go # Copy As on the results grid's cell menu: the selected rows as INSERT statements, an IN list or a Markdown table (literals: gosmo.ValueLiteral)
│       ├── query_panel_sort.go   # native DataGrid sort binding, SQL-typed comparison and per-result async order cache
│       ├── column_meta.go        # the Output Column Metadata block folded into a result's Messages
│       ├── cell_value.go         # classifies a grid cell as plain/XML/JSON/picture: XML/JSON to the value tree, a picture to its panel, plain to the grid's popup
│       ├── value_tree_dialog.go  # Show Value's tree for a hierarchical cell (tuikit TreeDialog + ShowValueTree; JSON/XML decoders picked in cell_value.go); over 100 KB or invalid opens as text
│       ├── picture_panel.go      # PicturePanel: a binary cell's picture (sniffed by magic bytes) decoded once off the UI goroutine, rendered by gotuipic; fit/zoom/pan state
│       ├── picture_panel_draw.go # PicturePanel rendering: title bar, toolbar + picture facts, the art centred or scrolled with scrollbars
│       ├── picture_panel_input.go # PicturePanel toolbar, keys, mouse (drag-pan, scrollbars, wheel) and File > Save of the original bytes
│       ├── plan_panel.go         # pops an Execution Plan tab out into its own closable panel
│       ├── live_plan_panel.go    # Activity Monitor's Show Live Execution Plan: another session's live plan, read-only
│       ├── completion_provider.go   # SQL completion.Provider: cursor-context resolution (FROM-scope, qualifiers) against the cached inventory
│       ├── completion_inventory.go  # per-database + per-server(sys schema) catalog cache and scalar UDF metadata for IntelliSense, async load
│       ├── completion_load.go       # the one lazy-load lifecycle every IntelliSense cache shares: latest + timeout, panic eviction, closed-connection eviction, popup refresh; completionAge: a read older than the asking editor is repeated once, the old data answering meanwhile
│       ├── completion_candidates.go # schema/table/column and scalar-function candidate lookup against the cached inventory
│       ├── completion_variables.go  # @name completion: the batch's variables and parameters (sqlparse.ScanVariables, VariableUseAt) and the common @@ functions, no inventory
│       ├── completion_parameters.go # "@name = " for a procedure call's next argument (sqlparse.ProcedureCallAt), each procedure's parameters read on first use and cached with its inventory
│       ├── completion_call_options.go # a call's named-argument value (variables, DEFAULT, NULL, literals) and its WITH options (sqlparse.CallPlaceAt)
│       ├── completion_system_parameters.go # common sys procedures' parameters by name (sp_help, sp_executesql, ...), grouped by the platforms that run them, no catalog read
│       ├── completion_column_lists.go # whole column lists: a select list's "*"/"q.*" expanded, an INSERT's columns; exact or not offered (resolveCtx.doubt)
│       ├── completion_return.go     # operands of a scalar function's RETURN (sqlparse.ReturnValueAt): built-ins, schemas, scalar UDFs
│       ├── completion_order_by.go   # a select list's aliases as whole ORDER BY items, and only the first branch's names after a set operation (sqlparse.OrderNamesAt)
│       ├── completion_joins.go      # whole conditions after a join's ON, from the foreign keys between its two sides (sqlparse.Query.Joins)
│       ├── completion_keywords.go   # contextual SQL keywords, aggregates and multiword clauses/windows, connection-scoped Fabric syntax
│       ├── completion_security.go   # GRANT/DENY/REVOKE grammar: permission lists, securables, columns, principals and options
│       ├── completion_security_load.go # lazy permission vocabulary and typed security catalogs, shared async cache lifecycle
│       ├── completion_authorization.go # ALTER AUTHORIZATION ON class::name: the securables whose owner can be changed
│       ├── completion_control.go    # statement keywords where a control-of-flow body starts: after BEGIN, TRY/CATCH, ELSE, an IF/WHILE condition
│       ├── completion_follow.go     # fixed words after a leading keyword or set operator (COMMIT TRAN, MERGE INTO, UNION ALL) and clause templates
│       ├── completion_pivot.go      # inside a half-typed PIVOT/UNPIVOT clause: aggregates, the source's columns, FOR and IN
│       ├── completion_ddl.go        # CREATE/ALTER/DROP headers: table column types, routine signatures and their first body keywords
│       ├── completion_ddl_names.go # the names only DDL takes: indexes, triggers, sequences, synonyms; statistics, schemas, principals, filegroups, server triggers (read when first asked for)
│       ├── completion_ddl_positions.go # past the name: a CREATE/ALTER/DROP's table, columns, constraints, CHECK/DEFAULT/filter expressions (sqlparse.DDLAt)
│       ├── completion_settings.go   # SET, ALTER DATABASE ... SET and SCOPED CONFIGURATION: the option tables (values, version, platform) and what goes at each place (sqlparse.SettingAt)
│       ├── completion_option_lists.go # options inside parentheses: WITH (...) and SET (...) of an index or table, ALTER DATABASE options' own groups (sqlparse.OptionListAt)
│       ├── completion_option_names.go # the catalog names an option takes: HISTORY_TABLE =, STOPLIST =, MOVE TO
│       ├── completion_table_hints.go # a table reference's WITH (...) hints by its role, conflicts left out, and the indexes INDEX and FORCESEEK name (sqlparse.TableHintsAt)
│       ├── completion_trigger_events.go # a trigger's FOR/AFTER/INSTEAD OF events, the DDL event groups included (sqlparse.TriggerEventsAt)
│       ├── completion_datatypes.go  # data-type positions elsewhere: DECLARE, CAST/CONVERT, ALTER TABLE columns, CREATE TYPE … FROM
│       ├── completion_builtins.go   # the built-in function table (kind, call shape, version, Fabric) and the keyword lists indexed from it
│       ├── completion_expressions.go # lightweight shared expression context: clause/frame analysis, CASE, DATEPART, scalar positions
│       ├── completion_star_modifiers.go # Fabric DW star modifiers: EXCLUDE/REPLACE/RENAME/LIKE/NOT LIKE after * and their arguments
│       ├── completion_collate.go    # COLLATE after a character expression or column type, then the collations (the server's, every known one for a Fabric expression), nearest first
│       ├── completion_calls.go      # suffix-preserving call edits and function templates for completed built-ins
│       ├── completion_signatures.go # builtin call help: the argument skeleton a fresh call gets and the editor's hover hint
│       ├── completion_function_options.go # contextual AI/JSON argument clauses and function-option completion
│       ├── completion_bulk.go       # OPENROWSET(BULK) options and values, gated by engine, format and parser version
│       ├── completion_predicates.go # predicate scanning: operand/operator positions and the operator choices after them
│       ├── completion_spatial.go    # spatial constructors and methods for catalog columns and declared scalar variables
│       ├── completion_relations.go  # resolves FROM-scope refs (CTEs, derived tables) to columns, with depth/cycle guards
│       ├── completion_crossdb.go    # cross-database names: the per-server database directory, HAS_DBACCESS-gated loads of another database's inventory, "db.schema." chains
│       ├── completion_linked.go     # linked-server four-part names: the linked-server list, a remote's databases and catalogs read through it (OPENQUERY, 10 s bound), "LS.db.schema." chains
│       ├── completion_lakehouse.go  # Fabric DW: CREATE EXTERNAL DATA SOURCE … LOCATION = '|' lists the workspace's Lakehouses by name and writes the OneLake root; cached per server+login, dropped on OE Refresh of the server or External Data Sources, Ctrl+R and disconnect
│       ├── completion_literals.go   # the string literals completion answers in (an option's value, NAME = '|'): a Lakehouse LOCATION, and OPENROWSET(BULK …)/BULK INSERT's DATA_SOURCE listing the database's external data sources (read with its catalog)
│       │
│       │  ── Activity Monitor ──
│       ├── activity_monitor.go        # ActivityMonitor state: tabs, toolbar, per-tab scroll, teardown; implements layout.Panel
│       ├── activity_monitor_draw.go   # persistent TabGroup pages, header/toolbar data binding and domain dashboard render adapters
│       ├── activity_monitor_canvas.go # per-tab native ChartCanvas bindings: render inputs, domain pin policy and Fabric extra-row controls
│       ├── activity_monitor_input.go  # TabGroup event delegation and collector/option shortcuts
│       ├── activity_monitor_history.go # activity.Store → HistoryView: one charts.Series per metric, colour roles
│       ├── activity_monitor_sample.go  # activity.Store.Latest() → SampleView: bars, KPIs, memory composition
│       ├── activity_monitor_tempdb.go # TempDB tab: space stack, per-file bars, top-session usage grid, configuration advisory
│       ├── activity_monitor_instance.go # Instance tab (Managed Instance only): the server's own pre-aggregated resource history, governor limits, job object
│       ├── activity_monitor_sources.go # App/warehouse binding and Fabric integration with the common feed lifecycle; feature state, controls, rendering and pin resolution live in fabricdw/
│       ├── activity_monitor_waits.go # Waits tab: charts and ranking from the activity store
│       ├── activity_monitor_waits_pane.go # Waits tab: chart canvas over the wait-type grid over the waiting-tasks grid it filters (ReportRegions)
│       ├── activity_monitor_progress.go # Progress tab: grid of the running commands that report progress, fed by the activity collector
│       ├── activity_monitor_tooltip.go # click-pinned chart readout: each tab's bucket times for tuikit charts.Pin, which owns the pin (identity, drift, drop) and draws charts.DrawReadout (shared with the Detail Browser strip) and charts.DrawAxisCallout
│       ├── activity_monitor_toolbar.go # toolbar cells per tab (rate, Pause/Continue, Refresh), overflow menu, and the collection-state summary and dashboard header
│       ├── activity_monitor_kill.go # Kill Process and Show Live Execution Plan for the tabs that list sessions (Waits, Block, Sessions, Progress): fresh lookup, confirm, identity recheck, KILL
│       ├── activity_monitor_proctab.go # Block and Sessions result grids: own connection, native procedure lookup/install, Refresh + Install in master, procedure options; Fabric Block bypasses procedures and native row actions
│       ├── activity_monitor_filter.go # the / filter of Sessions and Block: terms and column:term over the read on screen, Block keeping each found session's chain, and its field over the status bar; Sessions' header sort
│       ├── activity_monitor_block.go # Block-only logical SPIDs with display-only branches and documented lock-wait hints
│       │
│       │  ── Log File Viewer ──
│       ├── log_viewer.go              # LogViewer state, construction and layout: the selectors, the filter field and the grid; implements layout.Panel
│       ├── log_viewer_toolbar.go      # the toolbar cells: labels, disabled reasons, and the wording that names the file or files on screen
│       ├── log_viewer_load.go         # the read: which files the panel is pointed at, the concurrent read of each, and the recycle that renumbers them
│       ├── log_viewer_follow.go       # Follow: the timed read of what the current log gained, a recycle noticed, a read held while the grid is in use
│       ├── log_viewer_rows.go         # what the read becomes on screen: grid columns, the client-side filter, the summary line, the text helpers both use
│       ├── log_viewer_files.go        # choosing files: the family menu, the file menu, the multi-file checklist, Export, and the App-level recycle/refresh entry points
│       ├── log_viewer_draw.go         # toolbar row, entry grid, splitter, selected-entry details pane
│       ├── log_viewer_input.go        # HandleKey/HandleMouse: filter/grid focus, details scroll, gesture zones
│       ├── policy_history.go          # PolicyHistoryPanel (Policy Management ▸ View History): the policy and result selectors, the read, filter, export; one panel per server, re-pointed at another policy
│       ├── policy_history_rows.go     # its rows, no widgets: a row per target joined with its evaluation, and the details pane's clauses with their values
│       ├── policy_evaluate.go         # PolicyEvaluationPanel (Policy Management ▸ Evaluate): the policy checklist, the run (one policy after another, rows as they come, Stop), filter, export; one panel per server. The evaluator is gosmo's Policy.Evaluate
│       ├── policy_evaluate_rows.go    # its rows, no widgets: a row per target, or one saying why a policy has none, and the details pane's text
│       ├── ssis_operations_panel.go  # SSISOperationsPanel: active operations, executions, validations, all operations; one opened to its messages, executables or parameters, re-read while it runs; Stop; one panel per server
│       ├── ssis_operations_rows.go   # its reads and rows, no widgets
│       ├── viewer_panel.go            # viewerPanel, the shell LogViewer, PolicyHistoryPanel, PolicyEvaluationPanel and XEventViewer embed: toolbar row over grid + splitter + details pane; the F5/Escape keys and Export all but the last share
│       ├── xevent_session_dialog.go   # New Session / Session Properties: what the four pages share (catalog, edited events and targets, async column reads, alterXESession), the page set, New Session's create
│       ├── xevent_session_general.go  # their General page: name, New Session's template (gosmo.XESessionTemplates), startup, start/watch after create, causality
│       ├── xevent_session_events.go   # their Events page: event library (search, category, channel), selected events, Configure — global fields, filter text + clause builder, event fields
│       ├── xevent_session_storage.go  # their Data Storage page: targets, each target's parameters (defaults, required), Add/Remove; on Azure the blob container picker
│       ├── xevent_session_advanced.go # their Advanced page: retention, dispatch latency, memory, partition mode, 2025's maximum duration
│       ├── xevent_profiler.go         # XEvent Profiler: the Standard/TSQL templates (gossms_QuickSession* with a target), the OE folder's leaves, Launch Session (create if missing, start, Watch Live Data), Tools submenu / Alt+P, and the stop-session question on closing its viewer
│       ├── xevent_viewer.go           # XEventViewer (Watch Live Data / View Target Data) state, construction and layout; implements layout.Panel
│       ├── xevent_viewer_toolbar.go   # the toolbar cells per mode, the Filter prompt, the Choose Columns checklist (saved per session)
│       ├── xevent_viewer_feed.go      # the panel's own connection and the reader: event_file cursor / ring_buffer dedupe, poll backoff, latest + postAndWake, Background Tasks entry
│       ├── xevent_viewer_rows.go      # store → grid rows (a live RowSource), a batch applied, the summary line, Show Value and the cell menu (Open in Query Window, Show Plan, XML)
│       ├── xevent_viewer_draw.go      # toolbar row, event grid, splitter, details pane (fields and actions)
│       ├── xevent_viewer_input.go     # HandleKey/HandleMouse: F5–F8, F2 bookmarks, group rows (Enter/Space/Left/Right, glyph click), details scroll, gesture zones
│       ├── xevent_viewer_group.go     # Grouping and Aggregation: xevent.GroupEvents as collapsible tuikit RowGroup rows, the expanded set, selection kept by group/event across regroupings, both menus
│       ├── xevent_viewer_find.go      # Find (Ctrl+F, F3, Shift+F3 via the Edit menu's routing) and bookmarks (Ctrl+F2, F2, Shift+F2), over events in grid order, opening collapsed groups
│       ├── xevent_viewer_export.go    # Export menu: CSV, tab-separated, a CREATE TABLE + INSERT script to a file or a new query window
│       ├── xevent_viewer_settings.go  # Settings menu: the display (hidden columns, filter, grouping, aggregates) saved by name in config.XEventViewSettings, applied or deleted
│       ├── xevent_deadlocks.go        # Deadlocks (Extended Events folder, Tools menu): the viewer on system_health's deadlocks, its read over internal/deadlock and its summary columns; the details pane's Deadlock section on any xml_deadlock_report event
│       ├── xevent_merge.go            # Merge Extended Event Files: the prompt (Extended Events folder, File menu), the session-less viewer, the reader merging server .xel files by timestamp
│       ├── log_search_dialog.go       # Form/FieldRow Log Viewer search: server-side texts/date range, validation and Search/Clear/Cancel
│       │
│       │  ── Query Store ──
│       ├── query_store_reports.go     # the seven SSMS views: one table of title/description/default statistic/loader, and the typed rows (qsResult) both surfaces render — the Detail Browser's grid and the panel's chart
│       ├── query_store_report_loaders.go # each view's loader (gosmo report → qsResult), the Query-Store-off rows, and the metric/statistic value formatting they share
│       ├── query_store_panel.go       # QueryStorePanel state and native ReportRegions tree: selectors, chart, grids and two retained splitters; implements layout.Panel
│       ├── query_store_panel_toolbar.go # the two tool rows: each cell's label, its disabled reason, and the menu each selector pops
│       ├── query_store_panel_choices.go # typed native choice bindings; Query Store values, eligibility and accepted-change handlers
│       ├── query_store_panel_load.go  # the report read: the options the selections come to, the tracked-query set, the load, the plan pane's own read and the summary line
│       ├── query_store_panel_plans.go # what the plan pane's selection can do: Force/Unforce, Show Plan, Compare Plans, Script the force
│       ├── query_store_panel_draw.go  # domain toolbar/chart bindings; ReportRegions draws actual children
│       ├── query_store_panel_input.go # native event delegation and report refresh/drill commands
│       ├── query_store_series.go      # the panel's second chart mode: the cursor's query plotted per plan, interval by interval — a mode of the chart, not an eighth report
│       ├── plan_compare_panel.go     # Compare Showplan: two plans of one query as two grids (operators, statement properties); implements layout.Panel
│       ├── plan_compare_open.go      # Compare Showplan's entry points: the open plans, Compare Showplan... (a .sqlplan), Compare with ▸, the plan right-click menu
│       │
│       │  ── Detail Browser ──
│       ├── panel_title.go               # shared title labels and padded, theme-highlighted Refresh button for Detail Browser and Activity Monitor
│       ├── detail_browser.go            # Detail Browser, implements layout.Panel
│       ├── detail_browser_runs.go       # the fetch lifecycle (detailRuns over latest, per-node pending tokens), the per-node-type dispatch and fetchNodeDetails
│       ├── detail_browser_backfill.go   # bounded per-row backfill fan-out, used by the dependencies list
│       ├── detail_browser_server.go     # Server node: version/edition/paths/CPU/memory, then NUMA + disk volumes
│       ├── detail_browser_databases.go  # Databases folder: name/state/recovery, then one sys.master_files size read; Fabric DW catalog columns
│       ├── detail_browser_logins.go     # Logins folder
│       ├── detail_browser_login.go      # Login Details data/captions: identity, direct server roles, SID-based mappings, explicit server permissions and SQL-login status
│       ├── detail_browser_tables.go     # Tables folder count/space backfill; Columns, Keys, Constraints, Indexes and Triggers metadata
│       ├── detail_browser_object_pane.go # Object summary/definition and splitter; source tabs host the persistent Details child through TabGroup
│       ├── detail_browser_user.go       # Read-only user identity, direct roles/permissions and schema/role ownership from existing gosmo APIs
│       ├── detail_browser_user_pane.go  # User Details tab scope explanations for the shared read-only tab host
│       ├── detail_browser_schema.go     # Schema Details: existing object-pane layout, schema-scoped object lists and explicit permissions, without tree drill-down
│       ├── detail_browser_tabs.go      # Shared source TabGroup binding and SQL/results splitter policy; principals use GridTabs
│       ├── detail_browser_roles.go     # Database Role Details data/captions: identity, direct members and parent roles, explicit permissions, owned schemas and roles
│       ├── detail_browser_server_roles.go # Server Role Details data/captions: identity, direct members and parent roles, explicit SERVER permissions and owned server roles
│       ├── detail_browser_dependencies.go # Shared Used by metadata backfill and read-only reference definitions; uses the existing object pane and input routing
│       ├── detail_browser_table_summary.go # Table metrics and Fabric health summary
│       ├── detail_browser_view_summary.go # View definition adapter for the shared SQL editor
│       ├── detail_browser_module_definition.go # Procedure/function SQL and Fabric external-function parameters for the shared object pane; full-panel trigger definitions
│       ├── detail_browser_statistics.go # catalog-only statistics folders (Fabric creation flags; SQL Server counts) and a Fabric statistic's DBCC header
│       ├── detail_browser_group_schema.go # Group by Schema in Details: a grouped folder's schemas with object counts, a schema group's objects (the folder's query narrowed)
│       ├── detail_browser_storage.go    # Storage folders: partition functions and schemes
│       ├── detail_browser_security.go   # server Security families that are not logins: Credentials, Audits, Server Audit Specifications
│       ├── detail_browser_programmability.go # Programmability families: the Types folders and members, Assemblies, Rules, Defaults, Plan Guides
│       ├── detail_browser_external.go   # External Resources: external data sources, file formats, libraries
│       ├── detail_browser_azure_storage.go # an External Data Source's Azure Storage (ADLS/OneLake) folder listing, as the connection's Entra user or anonymously, and the Fabric DW OPENROWSET for a listed file
│       ├── detail_browser_snapshots.go  # Database Snapshots folder and one snapshot
│       ├── detail_browser_fulltext.go # full-text catalogs (population status), one catalog's indexed tables, stoplists and one stoplist's words, search property lists and one list's properties
│       ├── detail_browser_replication.go # Replication folder (distributor config), Local Publications/Subscriptions, one publication (articles + subscriptions), one subscription
│       ├── detail_browser_service_broker.go # the seven Service Broker families: each folder and its leaves, each leaf reusing its Properties page's finder
│       ├── detail_browser_resource_governor.go # Resource Governor: stored vs in-force configuration, pool and group grids with live DMV counters (blank without VIEW SERVER STATE), one pool / group / external pool
│       ├── detail_browser_database_mail.go # Database Mail: status, queues, profiles, accounts, latest failed items — each section "not visible" alone when its right is missing
│       ├── detail_browser_policy_management.go # Policy Management: the Policies, Conditions (and System) and Facets grids, one facet with its dependent conditions and policies
│       ├── detail_browser_ssis.go     # Integration Services: the dashboard (the catalog node), projects, packages with their last executions, environments and variables
│       ├── detail_browser_xevents.go    # Extended Events: the Sessions folder (state, startup, events, targets, dropped), one session's events + targets, one target's settings + runtime counters
│       ├── detail_browser_charts.go     # composition bars under the grid (a database's disk usage) and their pinned readout (charts.DrawReadout)
│       ├── detail_browser_ops.go        # the pane's write path: Delete over the grid's block/Ctrl+click selection (SelectedRows, never SelectionBounds)
│       ├── detail_browser_drill.go      # double-click navigation: a row selects the tree child it stands for (by row object key, else label), waiting for the folder's first load; Show Value otherwise; the server and database records' leading folder rows (childFolderRows)
│       ├── detail_browser_sort.go       # native DataGrid data/key binding, typed SQL row identities and display decoration, per-node sort keys; no host permutation or reload snapshots
│       ├── detail_browser_principal.go  # User/Login/Database Role/Server Role: shared GridTabs descriptors, flat-loader dispatch and domain-only guarded loading/cache/invalidation
│       │
│       │  ── SQL Server Agent ──
│       ├── agent_common.go              # shared Job/Alert/Notify enum formatters, generic async enable/disable/delete plumbing for every Agent entity
│       ├── agent_menu.go                # Agent node context menus (Start/Stop/Enable/Disable/Delete/View History) + New Job/Schedule/Alert/Operator entry points
│       ├── agent_explorer.go            # loads the Agent subtree: Jobs (User/System split)/Schedules/Alerts/Operators/administration reports folder
│       ├── agent_detail.go              # Object Explorer Details grids for every Agent node type (server/job/schedule/alert/operator/activity/history/categories)
│       ├── agent_reports.go             # the "SQL-only administration" folder's canned reports, plus the View History query behind a job's History action
│       ├── agent_job_props.go           # Job Properties dialog: page-set wiring + General/Targets page definitions
│       ├── agent_job_props_steps.go     # Job Properties Steps page: agent_job_step_list.go's list plus Start at Step, ordered update/delete/reorder/insert apply
│       ├── agent_job_step_list.go       # the job step list (grid, New/Insert/Edit/Delete/Move) shared by Job Properties > Steps and New Job > Steps; opens JobStepDialog and takes its result
│       ├── agent_job_step_dialog.go     # Job Step Properties dialog (General, Advanced; Previous/Next through the list), opened over either job dialog; writes to the list, never to the server
│       ├── agent_job_step_flow.go       # what a step does on success and failure: "go to step" kept as a reference to the step, numbered when shown or written
│       ├── agent_job_step_type.go       # a job step's types: which JobStepDialog edits, their names, the proxies each can run as
│       ├── agent_job_step_panel.go      # JobStepDialog's fields: the one mapping to and from a jobStepEdit
│       ├── ssis_job_step.go            # the command of a job step that runs a catalog package: dtexec arguments as SSMS writes them; Choose Package, which makes one for the step dialog
│       ├── agent_job_props_schedules.go # Job Properties Schedules page: attach/detach toggle grid against every shared schedule on the server
│       ├── agent_job_props_alerts.go    # Job Properties Alerts (job-response link toggle) and Notifications (e-mail operator/auto-delete condition) pages
│       ├── agent_job_props_history.go   # Job Properties read-only History page: recent run-level outcomes + selected-run message detail
│       ├── agent_schedule_props.go      # Schedule Properties dialog: General (identity/frequency/owner) built on agent_schedule_form.go + read-only Jobs page
│       ├── agent_schedule_form.go       # shared Occurs/Recurs-every/Weekdays/Relative/Daily-frequency/Duration form used by both New Schedule and Schedule Properties
│       ├── agent_alert_props.go         # Alert Properties dialog: General (identity/trigger/response scope/notification) + Response (operators to e-mail/response job)
│       ├── agent_operator_props.go      # Operator Properties dialog: General (identity/e-mail/category) + read-only Notifications (linked alerts/jobs) page
│       ├── agent_props.go               # SQL Server Agent Properties (the Agent node's menu): Alert System page — Agent's Database Mail profile; read-only note on Linux
│       ├── new_job_dialog.go            # New Job — newObjectDialog config (prefetch + create) for a job
│       ├── new_job_pages.go             # New Job's General/Steps/Schedules/Notifications page builders
│       ├── new_schedule_dialog.go       # New Schedule: General page from agent_schedule_form.go + a Jobs-to-attach page
│       ├── new_alert_dialog.go          # New Alert: General (alert definition) + Response (operators to e-mail) pages
│       ├── new_operator_dialog.go       # New Operator, a single General page
│       │
│       │  ── Standalone dialogs ──
│       ├── connect_dialog.go     # Connect dialog — TabGroup/Form composition, outer focus, options/prefill, show/hide
│       ├── connect_dialog_buttons.go # Native split action group, live gates and connection-form validation
│       ├── connect_dialog_connecting.go # Connect dialog — the attempt: connecting state, spinner, cancel
│       ├── connect_dialog_history.go # Connect dialog — History pane: pre-fill, highlight sync, Delete/Profile, reload, row labels
│       ├── connect_dialog_draw.go  # Connect dialog — responsive outer layout, hosted pages, History pane and shared sections
│       ├── connect_dialog_input.go # Connect dialog — modal keys/buttons and scope capture; children route their own input
│       ├── profile_dialog.go     # Connection Profile: native FormDialog over retained fields; profile name, operation ceiling and acceptance policy stay here
│       ├── device_code_dialog.go # Microsoft Entra Device Code sign-in: the code + URL, open for exactly as long as the sign-in
│       ├── find_replace_dialog.go # Edit > Find/Replace — tuikit's dialogs.FindReplaceDialog aimed at the active query editor; F3/Shift+F3/Ctrl+F3 and the XEvent viewer redirect
│       ├── go_to_line.go         # Edit > Go to Line (Ctrl+G): the shared line prompt over the active query editor
│       ├── filter_dialog.go      # Object Explorer > Filter Settings (a propsheet.FormDialog) — one propsheet.FieldsRow operator/value row per filterable property
│       ├── styled_lines_row.go   # styledLinesRow: an unfocusable propsheet.Row of fixed styled text lines, Filter Settings' header
│       ├── options_dialog.go     # Tools > Options — a propsheet.PropertySheet, one page per settings group, saved to config.json
│       ├── query_list_dialog.go  # Tools > Query List — switch between open query panels (a dialogs.ListDialog)
│       ├── object_search_dialog.go # View > Search Objects (Ctrl+P): names, columns or definitions in one database or all, debounced or on Enter; script, select from or open the Properties of a result, a definition's at the text found
│       ├── object_search_goto.go # Search Objects' Go To: the folders leading to each kind of object, and the walk that loads them, re-reads a stale one and offers to clear a filter in the way
│       ├── tasks_dialog.go       # Tools > Background Tasks — live task list + Cancel (a dialogs.ListDialog)
│       ├── help_dialog.go        # F1 help modal — helpLines in a dialogs.TextDialog
│       ├── status_history_dialog.go  # running, timestamped, capped log of status-bar messages
│       ├── update_check.go       # Help > Check for Updates — GitHub releases API + semver compare; what it offers follows version.InstallChannel
│       ├── update_dialog.go      # UpdateDialog — shows installed vs. latest release
│       ├── properties_dialog.go  # About + Object Dependencies (wraps dialogs.PropertiesDialog, the flat viewer)
│       │
│       │  ── Properties dialogs (propsheet-based) ──
│       ├── prop_dialog.go        # PropDialog — app orchestration for propsheet.PropertySheet on an existing object (show, lazy per-page loads and their runs, page actions, read-only gating)
│       ├── prop_apply.go         # PropDialog's write path: dirty-diff Apply and Script Changes, the commit-tracking step runner, commitRename, and applyPlan for a dialog whose pages' writes are ordered across pages
│       ├── server_warnings.go    # Which of the server's informational messages an Apply or New dialog adds to its success line (serverWarnings), fed by gosmo.WithMessages
│       ├── prop_detail_edit.go   # onDetailEdit/previewEdit: a list's grid row follows the detail fields below it as they are edited
│       ├── rights_written.go     # after an Apply that changed a grant, an owner or a role membership: which cached rights to forget, and the re-probe the menus and banners wait on
│       ├── new_object_dialog.go  # newObjectDialog — the shell behind the New <object> dialogs (one prefetch, all pages built at once, ordered create pipeline, Script Changes)
│       ├── name_set.go           # nameSet/nameMap: name sets and maps keyed by gosmo.NameKey under the scope's collation (server, database or msdb), so they agree with gosmo.SameName
│       ├── pending_edits.go      # newPendingEdits: the master-detail pages' pending-edit list (tuikit's propsheet.PendingEdits) comparing names under the scope's collation; pendingNamesRefusal (pendingRefusal over a list): their pre-Apply check of renames and of names a removal frees only on Apply
│       ├── prop_grid_helpers.go  # small cross-cutting helpers (boolStr, indexOf, orDefault, credNames, buildFilterInfoForm, redrawGrid/resetGrid, listAutoAlign)
│       ├── extended_properties_form.go # generic extended-properties add/edit/delete grid + the shared Extended Properties page every in-database object uses
│       ├── role_descriptions.go  # fixed descriptive text for built-in database/server roles
│       ├── perm_state.go        # the Grant/Grant With Grant/Deny/(none) cell state, the orig→current transition each one needs, and the per-scope gosmo adapters — shared by every permissions grid below
│       ├── securables_matrix.go  # generic database-securable Grant/Deny/Revoke grid + the shared Securables page for a user or database role
│       ├── membership_page.go    # shared Members page (add/remove principals) for Database Role and Server Role Properties
│       ├── role_row_locks.go     # locks the role-grid rows the connected login may not change (Login > Server Roles, User > Membership)
│       ├── owner_transfer_page.go # shared owner-transfer page behind Schema Ownership and Owned Roles
│       ├── server_permissions_matrix.go # server-scope securables grid, used by Server/Login/Server Role Properties
│       ├── effective_perms_page.go # read-only Effective Permissions page for a database principal (database/schema/object scope) and for a login
│       ├── server_props.go       # Server Properties: shared config-row plumbing + page registration
│       ├── server_props_general.go      # Server Properties > General page
│       ├── server_props_memory.go       # Server Properties > Memory page
│       ├── server_props_processors.go   # Server Properties > Processors page (affinity mask bit-twiddling)
│       ├── server_props_security.go     # Server Properties > Security page
│       ├── server_props_connections.go  # Server Properties > Connections page
│       ├── server_props_database_settings.go # Server Properties > Database Settings page
│       ├── server_props_advanced.go     # Server Properties > Advanced page
│       ├── server_props_permissions.go  # Server Properties > Permissions page
│       ├── resource_governor_props.go   # Resource Governor Properties: page set, General, Resource Pools and External Resource Pools pages; the planned Apply (phase order, then one RECONFIGURE or DISABLE)
│       ├── resource_governor_props_affinity.go # Resource Governor Properties pool pages' affinity: Automatic box and the scheduler/CPU grid (processor group 0 only)
│       ├── resource_governor_props_groups.go # Resource Governor Properties > Workload Groups page (pool dropdown, the pool's groups, the selected group)
│       ├── database_mail_props.go       # Database Mail Properties: page set, the planned Apply's phases, mailModel (names shared across pages before Apply), General and System Parameters pages
│       ├── database_mail_props_accounts.go # Database Mail Properties > Accounts page (SMTP settings; blank password = keep the credential)
│       ├── database_mail_props_profiles.go # Database Mail Properties > Profiles (accounts in failover order) and Profile Security (public/private grants, one default per principal)
│       ├── send_test_mail_dialog.go     # Database Mail > Send Test E-Mail: sp_send_dbmail, then follows the item and its error rows (Apply waits in the dialog, OK reports on the status bar)
│       ├── ag_dashboard.go                  # Always On dashboard panel: refresh loop, estimated data loss / recovery time, replica issues
│       ├── ag_dashboard_draw.go             # Always On dashboard: layout and drawing
│       ├── ag_dashboard_all.go              # Always On dashboard's all-groups view (the Always On root's Show Dashboard): per-group rollup and its issues column
│       ├── ag_delete.go                     # Delete Availability Group: the whole group through its primary, or only this instance's stale entry
│       ├── ag_props.go                      # Availability Group Properties: page set, General page, agOnPrimary (every page reads and writes through the primary)
│       ├── ag_props_backup.go               # Availability Group Properties > Backup Preferences page
│       ├── ag_props_routing.go              # Availability Group Properties > Read-Only Routing page; routing-list text parser and the three-phase apply order
│       ├── alwayson_menu.go                 # Always On context menus and operations: add/remove database, suspend/resume, listener, remove replica, failover (with the cluster-type refusal)
│       ├── ag_add_database_dialog.go        # Add Database to Availability Group: eligibility split and the reason each database was left out
│       ├── ag_add_replica_dialog.go         # Add Replica: the endpoint URL read through Connect (the instance's own @@SERVERNAME), then made editable
│       ├── ag_add_listener_dialog.go        # New Availability Group Listener: DNS name, port, DHCP or one address per subnet
│       ├── ag_listener_props.go             # Availability Group Listener Properties: port and added addresses, the only two things MODIFY LISTENER can change
│       ├── new_ag_dialog.go                  # New Availability Group: prefetch, shared page state, and the CREATE/JOIN/GRANT pipeline across three instances
│       ├── new_ag_pages.go                   # New Availability Group's General and Backup Preferences pages; the cluster-type/failover-mode rules
│       ├── new_endpoint_dialog.go            # New Database Mirroring Endpoint: the dialog, its pages and per-instance list, validation
│       ├── new_endpoint_configure.go         # its pipeline: master key, certificate and login per instance, the public-certificate exchange between them, endpoint creation, annotated Script Changes
│       ├── database_props.go               # Database Properties: General/Owner page definitions
│       ├── database_props_files.go          # Database Properties > Files page
│       ├── database_props_filegroups.go     # Database Properties > Filegroups page
│       ├── database_props_options.go        # Database Properties > Options page
│       ├── database_props_permissions.go    # Database Properties > Permissions page
│       ├── database_props_query_store.go    # Database Properties > Query Store page
│       ├── database_props_scoped_config.go  # Database Properties > Scoped Configuration page
│       ├── database_props_change_tracking.go # Database Properties > Change Tracking page
│       ├── database_props_resource_governance.go # Database Properties > Resource Governance page (Azure editions only): governor limits and current usage
│       ├── login_props.go        # Login Properties page definitions
│       ├── table_props.go        # Table Properties page definitions
│       ├── schema_props.go       # Schema Properties page definitions
│       ├── new_schema_dialog.go  # New Schema: name, AUTHORIZATION owner, permissions, extended properties
│       ├── role_props.go         # Database Role Properties page definitions
│       ├── database_principals.go # loadDatabasePrincipals: one read of users/roles/application roles; the grantee and owner pickers' rule
│       ├── new_role_dialog.go    # New Database Role: name, AUTHORIZATION owner, owned schemas, members, securables, extended properties
│       ├── new_server_role_dialog.go # New Server Role: name, AUTHORIZATION owner, members, server securables
│       ├── application_role_props.go # Application Role Properties: General (name, default schema, password)/Owned Schemas/Securables/Extended Properties
│       ├── new_application_role_dialog.go # New Application Role: name, default schema, password, owned schemas, securables, extended properties
│       ├── sequence_props.go     # Sequence Properties: General (every ALTER SEQUENCE option, Restart with)/Permissions/Extended Properties
│       ├── new_sequence_dialog.go # New Sequence: name, schema, type, values, cycle, cache, permissions, extended properties
│       ├── new_synonym_dialog.go # New Synonym: name, schema, base object (server, database, schema, name), permissions, extended properties
│       ├── user_props.go         # Database User Properties page definitions
│       ├── new_user_dialog.go    # New User: every CREATE USER form (for login, with password, without login, Windows, certificate / asymmetric key, Entra on Azure and 2022+), plus Owned Schemas and Membership
│       ├── server_role_props.go  # Server Role Properties: General/Members/Owned Roles/Securables
│       ├── role_general_page.go  # the General page both role dialogs share, over a deliberately narrow roleWriter (rename + change owner, nothing else)
│       ├── statistics_props.go   # Statistics Properties: General/Columns/Filter/Details/Histogram/Density Vector/Extended Properties
│       ├── index_props.go        # Index Properties: General/Options/Storage/Included Columns/Filter/Fragmentation/Extended Properties
│       ├── key_props.go          # Primary/Unique Key Properties, reusing most of Index Properties' pages
│       ├── fk_props.go           # Foreign Key Properties: single read-only General page
│       ├── partition_props.go    # read-only Properties for a partition function and a partition scheme
│       ├── policy_management_props.go  # Policy Management Properties — Enabled (sysadmin only, not on Express), history retention, log on success
│       ├── policy_category_props.go    # Manage Policy Categories — add, rename, remove, mandate for every database; one transaction, read-only without the right
│       ├── policy_props.go             # Policy Properties — General and Description; read-only for a system policy
│       ├── policy_export.go            # Export Policy — a policy as the XML file SSMS writes (the format is gosmo's)
│       ├── policy_editor.go            # the General page and texts New Policy and Policy Properties share: check condition, targets grid, evaluation mode, schedule, server restriction, and what each rules out
│       ├── policy_targets.go           # its targets model, no widgets: target sets with a condition per level, as grid lines and as a write takes them
│       ├── policy_condition_props.go   # Condition Properties — expression, description, dependent policies; read-only for a system condition
│       ├── policy_facet_props.go       # Facet Properties, read-only — the facet and its properties from gosmo's catalogue, dependent policies and conditions from the server
│       ├── ssis_catalog_props.go      # Catalog Properties (SSISDB) — encryption, cleanup, logging level; also ssisRefusal and the Permissions page its contents share
│       ├── ssis_environment_props.go  # Folder Properties and Environment Properties — description, variables with sensitive values masked, permissions
│       ├── ssis_project_props.go      # Project Properties, which Configure opens at Parameters — parameters, connection managers, environment references, permissions
│       ├── policy_condition_editor.go  # the Expression editor New Condition and Condition Properties share: clause grid, Add/Insert/Remove/Group/Ungroup, the selected clause's fields
│       ├── policy_condition_clauses.go # its model, no widgets: an expression tree as clauses and groups and back, typed values by property type
│       ├── security_policy_props.go # read-only Properties for a row-level security policy (state is the context menu's Enable/Disable)
│       ├── column_key_props.go   # Properties for the two Always Encrypted keys — the master key read-only, the column encryption key rotating its master key via ADD/DROP VALUE
│       ├── credential_props.go   # Credential Properties: identity and the secret (write-only)
│       ├── audit_props.go        # Server Audit Properties: single General page; its ALTER runs inside a disable window, so a failed re-enable is an applyCommitted error
│       ├── audit_specification_props.go # Server Audit Specification Properties: single General page
│       ├── backup_device_props.go # Backup Device Properties: General + Media Contents, the only place RESTORE HEADERONLY is run
│       ├── endpoint_props.go     # Endpoint Properties: General + Type Properties (protocol and payload)
│       ├── server_trigger_props.go # Server Trigger Properties: General + Definition, which a Detail Browser grid row cannot show
│       ├── database_trigger_props.go # Database Trigger Properties (database-scope DDL): General + Definition
│       ├── database_audit_specification_props.go # Database Audit Specification Properties: the audit it binds to, its action groups and its per-securable actions
│       ├── database_credential_props.go # Database Scoped Credential Properties: identity and the secret (write-only, and never blank-alterable — an omitted SECRET sets the stored one to NULL)
│       ├── certificate_props.go  # Properties for a certificate: General (the owner is its one write) and Signatures
│       ├── certificate_backup_dialog.go # Back Up Certificate: BACKUP CERTIFICATE to a file on the server, the private key to a second one when named
│       ├── new_certificate_dialog.go  # New Certificate: a generated certificate, private key under the master key or a password
│       ├── asymmetric_key_props.go  # Properties for an asymmetric key: General (the owner is its one write) and Signatures
│       ├── key_actions.go        # what the three key families share: the Owner row (ALTER AUTHORIZATION drops explicit permissions) and Remove Private Key
│       ├── key_signatures_page.go # the Signatures page of Certificate / Asymmetric Key Properties (ADD / DROP SIGNATURE), and a module's "Signed by" Details rows
│       ├── new_asymmetric_key_dialog.go  # New Asymmetric Key: a generated RSA_2048/3072/4096 key pair, private key under the master key or a password
│       ├── symmetric_key_props.go  # Properties for a symmetric key: General (the owner is its one write; algorithm and material are fixed at CREATE), and Encryption — add / remove its encryptions, each opening the key in the same batch
│       ├── new_symmetric_key_dialog.go  # New Symmetric Key: AES_128/192/256, encrypted by a certificate, an asymmetric key and/or a password, optional KEY_SOURCE / IDENTITY_VALUE (scripted as placeholders)
│       ├── master_key_props.go   # the database master key's node: Properties (General, and Encryption — the service master key's and password encryptions) and its Details view
│       ├── master_key_dialogs.go # Back Up Master Key and Regenerate Master Key, opening the key by password when the service master key does not
│       ├── master_key.go         # keyProtectionFields, the private-key / master-key sections of New Certificate and New Asymmetric Key
│       ├── database_snapshot_props.go # read-only Properties for a database snapshot: General + Files
│       ├── replication_monitor_panel.go      # Replication Monitor (W13): state, construction, layout of the four stacked grids (publications, subscriptions and agents, sessions, actions), the one-per-server entry point
│       ├── replication_monitor_panel_load.go # its reads (snapshot of every distribution database, an agent's sessions, a session's actions with MSrepl_errors detail), selection kept by key across refreshes, the refresh timer
│       ├── replication_monitor_panel_draw.go # its toolbar (Refresh, Auto refresh, History window, Failed sessions only) and drawing
│       ├── replication_monitor_panel_input.go # HandleKey/HandleMouse: Tab through the grids, splitter keys, gesture zones
│       ├── fulltext_props.go     # Full-Text Catalog Properties (General: set default; Maintenance: Optimize/Rebuild with accent sensitivity; Tables/Views), plus the owner and language pickers the full-text dialogs share
│       ├── fulltext_stoplist_props.go # Full-Text Stoplist Properties (General, Stopwords: add/remove words and languages)
│       ├── search_property_list_props.go # Search Property List Properties (General, Properties: register/remove)
│       ├── fulltext_index_props.go # a table's Full-Text Index Properties (General: change tracking, stoplist, property list; Columns: add/remove) and the column editor New Full-Text Index shares
│       ├── fulltext_index_ops.go # the table's Full-Text index cascade actions — Enable/Disable, Delete, Start Full/Incremental and Stop Population, Track Changes, Apply Tracked Changes — each refused or confirmed on a fresh read of the index; the population it starts followed in Background Tasks
│       ├── replication_props.go  # read-only Publication (General, Articles, Filter Rows, Snapshot, Subscription Options, Subscriptions) and Subscription (General, Agent, Synchronization) Properties
│       ├── assembly_props.go     # read-only Properties for a CLR assembly: General, Files, Routines
│       ├── type_props.go         # read-only Properties for the four user-type families, system data types and XML schema collections
│       ├── rule_default_props.go # read-only Properties for a standalone rule and a standalone default
│       ├── plan_guide_props.go   # Plan Guide Properties: General (enable/disable) + read-only Query
│       ├── external_resource_props.go # read-only Properties for external data sources, file formats and libraries
│       ├── queue_props.go        # Queue Properties (writable): the ALTER QUEUE settings that change in operation; its ALTER rights are not its Delete's
│       ├── route_props.go        # Route Properties (writable): ALTER ROUTE, which cannot clear a setting — emptying a row is an error, never a no-op
│       ├── service_props.go      # read-only Properties for a Service Broker service
│       ├── contract_props.go     # read-only Properties for a contract (there is no ALTER CONTRACT at all)
│       ├── message_type_props.go # read-only Properties for a message type
│       ├── remote_service_binding_props.go # read-only Properties for a remote service binding (works on MI; only its CREATE is edition-gated)
│       ├── broker_priority_props.go # read-only Properties for a conversation priority: the right that would gate its ALTER cannot be read
│       │
│       │  ── New <object> dialogs ──
│       ├── new_database_dialog.go # New Database — newObjectDialog config, runs CREATE DATABASE
│       ├── new_database_pages.go  # New Database's page definitions
│       ├── detach_database_dialog.go # Detach Database — newObjectDialog config, runs sp_detach_db and shows the files it leaves on disk
│       ├── shrink_database_dialog.go # Shrink > Database — script-only newObjectDialog for DBCC SHRINKDATABASE, plus the Shrink cascade, size wording and WAIT_AT_LOW_PRIORITY row Shrink > Files shares
│       ├── shrink_files_dialog.go # Shrink > Files — script-only DBCC SHRINKFILE for one file picked by type, filegroup and name: release unused space, shrink to a target MB, or EMPTYFILE
│       ├── attach_database_dialog.go # Attach Database — browses the server for a primary .mdf, reads its file list back with DBCC CHECKPRIMARYFILE, runs CREATE DATABASE ... FOR ATTACH
│       ├── new_login_dialog.go    # New Login — newObjectDialog config, runs CREATE LOGIN
│       ├── new_login_pages.go     # New Login's page definitions
│       ├── new_index_dialog.go    # New Index — the six index types the Indexes folder offers, one newObjectDialog config
│       ├── new_index_pages.go     # New Index's page definitions; which pages exist follows the index type
│       ├── new_statistics_dialog.go # New Statistics — column list, filter, sampling, NORECOMPUTE, INCREMENTAL
│       ├── new_column_master_key_dialog.go     # New Column Master Key — the 0x… signature is pasted; it cannot be computed here
│       ├── new_column_encryption_key_dialog.go # New Column Encryption Key — likewise for ENCRYPTED_VALUE
│       ├── new_credential_dialog.go            # New Credential
│       ├── new_audit_dialog.go                 # New Server Audit — file/application-log/security-log destination and the queue-delay rule
│       ├── new_audit_specification_dialog.go   # New Server Audit Specification — the audit to bind to and its action groups
│       ├── new_backup_device_dialog.go         # New Backup Device — the disk or tape alias a backup destination can name
│       ├── new_database_audit_specification_dialog.go # New Database Audit Specification — the audit to bind to, its action groups and its per-securable actions
│       ├── new_database_scoped_credential_dialog.go   # New Database Scoped Credential
│       ├── add_external_data_source_dialog.go  # Add External Data Source (External Data Sources folder) — a FormDialog like ProfileDialog: a name, a URL and, off Fabric DW, a database scoped credential; edsDialog, the base it shares with Add Lakehouse
│       ├── add_lakehouse_dialog.go             # Add Lakehouse (Fabric DW's External Data Sources) — an edsDialog: a name and the workspace's Lakehouses from the LOCATION IntelliSense cache; creates an external data source at the chosen one's OneLake root
│       ├── new_fulltext_catalog_dialog.go       # New Full-Text Catalog — owner, default, accent sensitivity
│       ├── new_policy_dialog.go                 # New Policy (Policy Management) — name, the shared policy editor and texts; one write creates it with its targets
│       ├── import_policy_dialog.go              # Import Policy (Policy Management ▸ Policies) — reads a policy file, shows what each object in it meets on the server, asks before replacing; one transaction
│       ├── create_ssis_catalog_dialog.go       # Create Catalog — what the server lacks, CLR consent, startup clean-up, master key password, the steps; offers the key's backup after
│       ├── deploy_ssis_project_dialog.go       # Deploy Project — an .ispac on this machine or a catalog project, reviewed, into a folder; a failure shows what its operation logged
│       ├── execute_ssis_dialog.go              # Execute Package (environment, parameters for the run, logging, 32-bit), Create Job or a job step's command from the same choices, and Validate
│       ├── ssis_object_dialogs.go              # New Folder, New Environment, Project Versions, Export Project
│       ├── new_policy_condition_dialog.go       # New Condition (Policy Management) — name, facet, the shared expression editor, description; one statement
│       ├── new_fulltext_stoplist_dialog.go      # New Full-Text Stoplist — empty, from the system stoplist or a copy of one (this database or another)
│       ├── new_fulltext_property_list_dialog.go # New Search Property List — empty or a copy of one, in this database or another
│       ├── new_fulltext_copy_source.go          # the two dialogs' "Copy from database" picker: another database's lists read once when chosen, latest-only, CONNECT asked first
│       ├── new_fulltext_index_dialog.go         # New Full-Text Index (the cascade's Define…) — key index, catalog, filegroup, change tracking, stoplist, property list, columns; REFERENCES asked in preflight
│       ├── new_snapshot_dialog.go              # New Snapshot — CREATE DATABASE … AS SNAPSHOT OF, data files only
│       │
│       │  ── Backup & Restore ──
│       ├── backup_common.go      # helpers shared by the Backup and Restore dialogs
│       ├── server_filesystem.go  # dialogs.FileSystem over gosmo — what Browse lists is the SQL Server host's disks, not this machine's
│       ├── backup_dialog.go      # Back Up Database dialog — options form + in-place progress
│       ├── backup_dialog_input.go # Back Up Database HandleKey/HandleMouse
│       ├── backup_dialog_actions.go # Back Up Database actions: browse destination, Validate, Script, Start Backup (destination check, run, verify), button dispatch
│       ├── backup_dialog_buttons.go # Declarative native form actions; SQL handlers stay in the dialog
│       ├── restore_dialog.go     # Restore Database dialog — options form, backup-set inspection
│       ├── restore_dialog_draw.go  # Restore Database rendering
│       ├── restore_dialog_input.go # Restore Database HandleKey/HandleMouse
│       ├── restore_dialog_buttons.go # Native form, inspection, file-location and progress action groups
│       ├── restore_dialog_ops.go # Restore Database's background-task execution + history/file-list lookups
│       ├── restore_dialog_plan.go # Restore's plan from history: the plan entry, its preview, the optional tail-log backup, and running or scripting the full → differential → log sequence
│       └── restore_dialog_files.go # Restore's File Locations view: the three relocation choices, the per-file preview and the MOVE clauses behind it
```

### Why the permission gate is its own package

`internal/tui/gate` is the one package carved out of the flat `tui`, as a pilot
for the 2026-09-17 question of whether `tui`'s size (228 files, 62 374 LOC,
47 % never touching `*App`) costs anything. Only `permission_gate.go` (1 127
LOC) and its names test moved; the other gate tests drive
`App.objectOpsMenuItems`/`explorerNode`/`propPage` and stayed, as did
`withRequires`/`withRequiresOn` (`prop_page_gate.go`, they take a `propPage`).

`touch internal/tui/app.go` → `go test -c ./internal/tui/`, eight interleaved
pairs: median 3.9 s before, 3.4 s after, ranges 3.08–4.56 s vs 2.56–4.66 s.
Spread exceeds the difference: **splitting `internal/tui` does not buy compile
time**, so the flat package stands. Don't re-open it on build speed without a
new measurement. The split stayed for the compiler-enforced boundary: `gate`
cannot reach `App`, so the fail-open rule cannot acquire a dependency on app
state.

## Common tasks

### Splitting a large file

Over ~900 non-test lines is a prompt to split a file (not a defect) when a
change lands there anyway, along its own section comments: extract by exact
line range, diff byte-for-byte against the original, then delete the source.
A new `internal/tui` file needs a § Package map row in the same commit
(`TestPackageMapListsEveryTUIFile`).

### Adding a new dialog

Add an accessor to `app_dialogs.go` (`func (a *App) xDialog() *XDialog {
return dialogOf(a, NewXDialog) }`) and list it in `everyDialog`
(`app_dialogs_test.go`; `TestEveryDialogAccessorIsInEveryDialog` checks).
`dialogOf` builds the dialog on first use and registers it (tuikit's
`dialogs.Lazy`);
`a.modals.Sync` (a `dialogs.Stack`) pushes it on top when its `Show()` flips
it visible and routes it all input until it closes; draw order and key/mouse
routing follow. For the widget, follow the `ModalDialog`
skeleton in tuikit's `README.md` § Adding a new dialog in an application.

### Adding a Properties page

A `PropDialog` is a `[]propPage` (`prop_dialog.go`): a title plus a `load` that
builds rows and closes over pointers to them so Apply can diff. Pages load
lazily. Add the builder beside the object's `*_props*.go` files and register it
in its page slice (`server_props.go` is the clearest example). A page that
renames its object sets `propPage.renames` so its apply runs last, and threads
the name as a `*string` shared across pages, or later pages use the stale one.

### Adding an Object Explorer node type

Add the `NodeType` in `tree_node.go` and its row (class, name, glyphs) in
`tree_node_kinds.go`'s `nodeKinds`; register a `childLoader` in `explorer_loaders.go`'s
`childLoaders` (it gets a `loaderCtx` and the node, runs
off the UI goroutine) and put the loader with its peers (`explorer_*.go`). Its
context menu is a `menuBuilder` in the same file's `nodeMenus`, written beside
the loader; no entry gives New Query + Refresh, and a Properties-only leaf uses
`propertiesOnlyMenu`. Script as, Rename/Delete and Filter come from their own
tables via `contextMenuItemsForNode`.

### Adding a menu or toolbar item

`menu.go`/`toolbar.go` items gate on `Enabled: func() bool { return
a.selectedServerConn() != nil }`-style predicates. An item that can be invoked
when its action is impossible must be gated, never a silent no-op.

## The mouseDragging idiom

tcell's all-motion tracking resends the held button on every motion event.
The library half of the answer — `core.PressLatch` per widget acting on
`Button1`, `ModalDialog.TrackPress` on the button row, `core.Gesture[Z]` per
router ("a press claims the gesture"), `dialogs.Stack` handing a release to
every open dialog, `dialogs.FieldGesture`, `Show()` clearing latches, and one
`core.Gesture` inside each multi-zone widget (`DataGrid`, `Editor`,
`TreeView`, `propsheet.Form`) — is tuikit's `ARCHITECTURE.md` § Mouse
gestures (`~/go/tuikit`). Read it first.
This section is how goSSMS's routers follow it.

`App.handleMouse` keeps a gesture-wide `core.PressLatch` (`App.buttonPress`,
set and cleared from the raw event before positional branching) to tell a fresh press
from a continuation, and records the claiming region in `App.gestureOwner`
(`app_events.go`). Other application routers hold `core.Gesture[Z]` as
`dragZone`: `propsheet.PropertySheet` (inside tuikit), and `QueryPanel`,
`LogViewer`, `XEventViewer` and `DetailBrowser`.
`DetailBrowser` reads `Owner()` instead of `Route`, because its grid takes
the wheel mid-gesture.
Query Store, Replication Monitor, PlanCompare and Always On declare persistent
native `containers.ReportRegions` trees. The composition owns real child
placement, clipping, splitters, focus, overlays, release and capture. Always On
retains content-sized sections, data-space focus eligibility and local
held-wheel forwarding; the outer App wheel policy is unchanged. SQL, collection,
commands and borrowed-resource lifetime remain in the application.
Activity Monitor delegates chrome/page capture, cancellation and overlay routing
to its persistent tuikit `TabGroup`. Each dashboard hosts a persistent native
`charts.ChartCanvas`, which owns the buffer/cache, viewport, scrollbar/input
mechanics and render-hit-readout ordering. The leaf supplies existing domain
renderers, pin policy and Fabric's extra controls, forwarding its fresh/held
verdict to the native canvas; procedure leaves host the existing `DataGrid`.
History declares its four sections through native `ChartSections`; tuikit owns
stacking, clipping, panel fallback and hit aggregation. The Waits section binds
`NarrowPanel: 1` so its wait chart, not CPU, survives the single-panel layout.
Metric groups, fixed scales, sample time and SQL/collector policy remain here.
Sample also declares its four groups: native `ChartSidePanel` bounds Load Factor
beside Waits using the vertical chart's preferred width, and native
`StackedBar.Panel` sizes the memory snapshot from its clipped allocation.
Section placement, plot insets and hit aggregation are not host callbacks.
QueryPanel's outer gesture distinguishes editor, splitter and results group;
the persistent `TabGroup` owns all capture and routing within the lower region.
It hosts one shared Grid/Text control plus the actual Messages editor and
PlanView, and owns the strip/content/footer partition. Query retains data
binding, SQL-aware sorting and the editor/results focus ring.

`App` also snapshots the modal layer per gesture (`gestureOverlay`, a
`core.OverlayGuard` over `overlaySnapshot`) and drops held `Button1` across a
change:
otherwise clicking a context-menu item that opens a dialog and twitching before
release fires whatever dialog button is under the pointer.

The dialogs that route an open drop-down list ahead of `ConsumeOutsideClick`
(Backup, Restore, Filter, Options) call `TrackPress` first.

### dialogs.FieldGesture

The protocol — `Release` above `ConsumeOutsideClick`, `Replay` before
hit-testing, `Claim` on the press, `Clear` in `Show` — and why each call sits
where it does is tuikit's `ARCHITECTURE.md` § dialogs.FieldGesture. goSSMS
enforces it over its own dialogs and tuikit's from the source:
`TestEveryDialogWithATextFieldOwnsAFieldGesture` and
`TestFieldGestureCallsAreOrderedCorrectly` (`dialog_gesture_test.go`, which
reads tuikit's `dialogs` through `go list`); the five tests in
`internal/tui/dialog_drag_test.go` fail on a mutation of any of the three main
calls. The release to the *focused* field, as opposed to the one that claimed
the press, is tuikit's `dialogs.ForwardReleaseToFocusedField`: it covers a
focused `*editor.Editor`, which no goSSMS dialog hands `FieldGesture` (it
takes any `core.MouseHandler`, but every `Claim` here is a text field).

## Async result delivery: postAndWake

A background goroutine reports with `App.postAndWake(fn)` — never
`a.wake.Queue` then `wakeEventLoop` by hand. The mechanism is tuikit's
`loop.Poster` (`App.wake`): `postAndWake`, `drainPending`, `wakeEventLoop`
are forwards to its `Post`, `Drain` and `Wake`; `quit` first cancels listing
registries and closes Details, then calls `Close`,
which hold the coalesced non-blocking wakeup and the gate ordering
`screen.Fini()` against a wake in flight. The wakeup must be sent *outside* the posted
closure, from the background goroutine: `Run()`'s `loop.EventLoop` (wired by
`App.eventLoop`) drains callbacks only when it wakes for an `EventQ()` event, so a wakeup nested in the closure waiting to be
drained never fires, and the result sits until an unrelated keypress. Shipped
bug: Object Explorer nodes stuck on "Loading...", in every async path at the
time.

A bare `wakeEventLoop()` is legitimate only for a clock-driven redraw with no
callback. `App.animateUntil` (`app.go`) is that loop, written once: the
`QueryPanel` elapsed-time ticker, create/properties spinners, the progress
dialog and `ConnectDialog`'s connect spinner.

### The other direction: FileDialog.showBusy

`dialogs.FileDialog` is the one place painting outside the draw cycle:
`dialogs.FileSystem` is synchronous, so a remote one (`internal/tui/serverFS`)
blocks the event handler for a round trip. `showBusy` draws a "Listing ..."
line and calls `Screen.Show()` before the call so the wait doesn't look like a
hang. It repaints only for a `dialogs.BlockingFileSystem` (`serverFS`, not
`LocalFileSystem` — locally it would just flicker). Don't fold it into the
normal draw cycle: there is no frame between keypress and blocked call. An
async `FileSystem` was deliberately not built — it turns Tab completion and
the overwrite check into callback chains for a wait the indicator explains.

Timings: the old "ten seconds for `C:\Windows\System32`" is history, fixed by
gosmo's `enumFileSystemDMF` `WHERE level = 0` filter (without it
`sys.dm_os_enumerate_filesystem` walks the subtree). Measured 2026-08-14 on
win10cli: System32 4551 entries 1.2 s, `C:\Windows` 35 ms, `C:\Program Files`
11 ms. Don't size `serverFileSystemTimeout` off the old number.

### Starting the goroutine: safego

Start with **`App.safego("what", fn)`**, never a bare `go func()` — it is the
goroutine plus a labelled recover, and hand-written halves eventually miss the
`defer`. The mechanism is tuikit's `loop.Runner` (`safego.go` builds one per
call over `postAndWake`, `reportPanic` and `maxRowFetchConcurrency`); the rules
below are gossms's use of it.

The one exception is the bounded pool **`App.fanOut(n, what, work, onPanic)`**
(`safego.go`; Detail Browser backfill, Log File Viewer per-file reads). It
recovers each item separately (`loop.Runner.FanOut`), so a panic costs that
item, not its worker's queue; `onPanic` runs *before* `fanOut` returns, which is how backfill queues
`markFailed` ahead of the caller caching its rows.

`App.FlushSaves` (`app_saves.go`) runs one bare goroutine — a `WaitGroup.Wait`
it abandons at its deadline. It starts after the event loop is gone and
cannot panic, so there is no status bar to report to and nothing to recover.

### When the goroutine latched UI state first: safegoRepair

When the *caller* latched UI state before the `go` — a busy flag,
`SetApplying(true)`, a `"Loading..."` placeholder — the release lives in the
goroutine body or its posted callback, and a panic skips both: the latch lives
forever (Execute disabled for the panel's lifetime, a Properties dialog inert
to its Cancel button, a task counted as running forever). Use
**`App.safegoRepair(what, repair, fn)`**: `safego` plus `repair` queued on the
UI goroutine only when `fn` panics, before the panic is reported (so the panic
is the status bar's last word). `repair` already runs on the UI goroutine —
call the UI directly, no second `postAndWake` (`App.tasks.Finish(t,
loop.ErrTaskPanicked)`, not `Done`, for a task).

A resource the same panic would leak — a `CancelFunc`, a channel a ticker
selects on — is released by `defer` *inside* `fn`, not by `repair`.
`QueryPanel.startRun` is the example: `defer cancel()` and `defer close(done)`
on entry, else the elapsed-time redraw (`App.animateUntil`) wakes the loop
every second forever.

The live DMV poller checks completion again after its wait, before starting
another read. A sample already in flight when the query finishes remains
eligible for reporting.

When the latch is a plain busy flag guarding a single-flight button, let
tuikit's **`loop.Runner.GoOnce`** own it instead (`a.runner().GoOnce`): it
sets the flag, and releases it in the posted result callback or, on a panic,
in the repair. A dialog's page buttons reach it through `goPageActionOnce`
(`prop_dialog.go`), which also drops a result for a showing since closed.

Test like `TestPageActionLatchClearsWhenTheActionPanics`: panic the action,
then assert the *next* one still runs — a flag check passes on a dead latch.

## Latest-only loads: latest

`latest` owns "start a load, cancel the one it replaces, drop stale results".
It is tuikit's `loop.Latest` (`~/go/tuikit/loop/latest.go`, where its
contract's tests live), aliased in `internal/tui/latest.go` so the sites keep
the short type name; the rules below are how gossms uses it. Almost every async read is latest-only, and many sites own a
`latest` — among them an Object Explorer node's children (`object_explorer.go`), the
completion inventory, the Query Store panel's report/plan pane/series, the Log
File Viewer's read, a `newObjectDialog` prefetch, the Detail Browser fetch,
Object Dependencies, the full-text New dialogs' copy-from list read, each kind of load in Back Up and Restore (one `latest` per
kind — database list, history, analysis, file list, target check, script — so
one kind never supersedes another; all abandoned by `show` and `Hide`), the
Attach and New Snapshot file reads, and Results to Text formatting of a large
set (`QueryPanel.showResultsText` — CPU, not a read, but superseded the same
way), and Format Document on large text (`formatActiveDocument`, likewise CPU;
it also drops a result whose text changed meanwhile).

**Both halves matter.** The token drops a superseded result, so a slow fetch
can't overwrite a fresher one; the cancel stops its queries so they release
their connection now, not at timeout — else holding Down through a folder
queues the final row behind one read per row passed. Three shipped bugs
brought this here: Refresh left replaced nodes' loads running, a Properties
dialog's page loads reached its next showing, and the Detail Browser never
cancelled fetches it moved past.

- **`Begin(parent)`** derives from `parent` — the connection's `Context()`,
  never `context.Background()`. **`BeginTimeout(parent, d)`** adds its own
  deadline (node fetch `childFetchTimeout`, property pages `propFetchTimeout`,
  completion inventory).
- **`Done(token)`** reports whether `token` is current and, if so, releases the
  run's context — cancelled, not dropped, or it stays registered on its parent
  (timer armed, for `BeginTimeout`) for every run ever started.
- **`Cancel`** stops the run **without** superseding it — a result already in
  flight still lands (a stopped feed's final batch; `Begin` does it before
  starting the replacement). **`Abandon`** supersedes too — for a result with nowhere to go
  (panel closed, node left the tree, selection cleared). Using `Cancel` for `Abandon` is the
  easy mistake: the run stops but its `Done` still reports current.
- **`seq` is never reset.** A per-showing counter restarting at 0 lets the
  previous showing's first result pass the next showing's guard (the R5 bug).
  The zero value is usable; clear with `Abandon`, never re-zero.

All methods run on the UI goroutine; no locking.

For a single-result read, `loop.RunLatest` composes Begin, Runner.GoRepair,
Post and Done. Dependencies, Attach file-list reads and Query Store reports
use it. The caller supplies a request snapshot, timeout, optional eligibility
and panic repair, and result presentation. The helper releases the current
context before eligibility and rejects obsolete completions and repairs.
Cancel still permits a queued result; close or a superseding no-read request
uses Abandon. Progressive reads and writes keep their existing orchestration.

`PropDialog` is the one site keeping the halves apart: `propsheet.PropertySheet`
already numbers page loads with its own `seq`, so a `latest` per page would
shadow it. The cancel, which `tuikit` must not learn about, is `PropDialog`'s
`pageRuns` (a `CancelFunc` per page index; re-armed by `onLoadPage`, drained by
`show`/`onClose`). `PropertySheet.Refresh` refuses to re-dispatch a page still
loading, since the host was never told the first load was superseded.

**A site needing more bookkeeping wraps `latest`.** `detailRuns`
(`detail_browser_runs.go`) embeds one and adds the run's node and the per-node
`pending` map; its `stop`/`supersede` shadow `Cancel`/`Abandon` so a caller
can't stop a run and leave its pending entry behind.

Tables and its four family folders, Views, Procedures and Functions (including
their system folders and External Functions), a database's Users and the server's Databases folder share immutable typed records and
one connection-bounded producer between tree and Details (`explorer_listings.go`).
Consumers share a live read, or raw records Details retains; a tree-only load
that already finished keeps none for a later Details selection.
The tree keeps its original latest token/deadline and materializes fresh nodes
in a worker; an unsuccessful primary uses the original loader at most once on
the remaining budget. Other child loaders retain their legacy route.
Completed raw data is an optional Details result/current sidecar, not a second
cache. Refresh and catalog writes retire sources before the outer batch starts
replacement tree/Details reads; grouping only replaces projections and keeps
loaded object identities. A schema group's data refresh marks its canonical
listing owner stale. Its drill transfers fresh raw before retiring synthetic
groups; same-group reselection preserves only an unchanged row/revision request.
Worker outcomes close independently of UI delivery, and shutdown synchronously
cancels registrations before closing the poster.
Tree-token and Details-run ownership are separate from listing eligibility:
a closed peer with a still-visible folder ends its current load with an
uncached error, never stale data.
Provider panics end Details without caching an error, so reselect can retry.
Table-child writes refresh the Tables aggregates as projections, while their
changed child catalogs still receive data invalidation. Actual table changes
retire raw; mixed writes batch both paths before refetch, with data taking priority.
Table Properties explicitly marks listing-neutral pages. Snapshot all dirty-page
capabilities before Apply resets forms; Permissions and mixed saves remain data
invalidations because they can change catalog visibility.
Module folders preserve Created/Modified fields and function types without
aggregate reads; flat and schema projections share the same source. Object
Properties include the canonical listing owner even when the object's direct
parent is an uncached schema group.

## Developing against local gosmo, tuikit and gokit checkouts

The `dev-with-local-gosmo` skill and `CLAUDE.md` own this. In short: `go.mod`'s
`replace github.com/radix29/gosmo => ../gosmo`,
`replace github.com/radix29/tuikit => ../tuikit` and
`replace github.com/radix29/gokit => ../gokit` are **active** in development
and `require` is only a floor, so a clone without the siblings does not build, and odd behaviour
may come from uncommitted or untagged library code (`git -C ../gosmo
status`/`log`, likewise `../tuikit` and `../gokit`). At release: tag and push each library,
bump its `require`, comment out its `replace`, build and test clean, then tag
gossms.

## Dependencies

Direct requires in `go.mod`:

| Package | Purpose |
|---------|---------|
| [github.com/gdamore/tcell/v3](https://github.com/gdamore/tcell) | Terminal rendering, keyboard & mouse events |
| [github.com/radix29/gosmo](https://github.com/radix29/gosmo) | SQL Server management objects |
| [github.com/radix29/tuikit](https://github.com/radix29/tuikit) | Widgets, dialogs, layout, charts — the TUI library under `internal/tui`; sibling checkout via `replace`, as gosmo |
| [github.com/radix29/gokit](https://github.com/radix29/gokit) | Standard-library-only helpers, sibling checkout via `replace`: `fileutil` (WriteAtomic, WithLock — config.json, gossms.key, tracked queries, saved scripts, the audit log; OpenLog — gossms.log's startup rotation and owner-only mode), `secret` (gossms.key and AES-GCM Seal/Open — saved passwords; the per-connection AAD and its v2–v4 prefixes stay in `config/secret.go`), `textenc` (the one BOM-driven text decoder: File > Open/Save, `--file`, data import, .sqlplan), `textutil` (OneLine/Collapse/Visible, Nullable, AllDigits), `slicex` (Map, IndexOr: the slice helpers the standard library's `slices` leaves out), `export` (CSV/TSV RecordWriter and its inverse RecordReader, JSON/XML result writers; gossms maps SQL Server types to its Kinds with `sqltext.ExportKind`), `format` (the JSON and XML formatters behind `internal/format`) |
| [github.com/microsoft/go-mssqldb](https://github.com/microsoft/go-mssqldb) | The SQL Server driver, which gosmo connects through; `internal/query` imports it only for `NullUniqueIdentifier` (a GUID's grid text). `GO` splitting is `sqltext.SplitBatches` |
| [github.com/golang-sql/sqlexp](https://github.com/golang-sql/sqlexp) | Interleaved result-set/message stream, so PRINT and errors arrive in order — `internal/query` |
| [github.com/clipperhouse/displaywidth](https://github.com/clipperhouse/displaywidth) | Terminal column width: `core.DisplayWidth` wraps it, and `internal/cli` calls it directly (no tcell there) |
| [github.com/pkg/browser](https://github.com/pkg/browser) | Opens the Entra sign-in page. `installEntraSignIn` sends its `Stdout`/`Stderr` to `io.Discard` — output would land on tcell's terminal |
