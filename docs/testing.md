# Verifying a change in goSSMS

Read when writing or running tests, and before calling anything done.
Commands: `CLAUDE.md` § Build & verify.

`go test ./...` passing is not "the change works" — nearly every real bug was
caught by driving the built binary. For TUI or database changes, run it:

- **TUI** — headless tmux: `tmux new-session -d -s t -x 100 -y 30 <binary>`,
  `tmux send-keys -t t ...`, `tmux capture-pane -t t -p` (`-p -e` for SGR
  codes, to tell focused from selected). Send `Escape` in its **own**
  `send-keys` — batched, tcell reads `\x1b<key>` as Alt+key. Check focus by
  capture after each key rather than counting `Tab`s. Verify actual arrow-key
  routing and selection styling, not just changing footer labels. Capture full pane height
  before concluding a dialog closed. Judge alignment by visual width
  (combining marks 0, wide 2), not by how the captured text looks — a viewer
  counting a combining mark as a column fakes a shifted border. tmux 3.6 also
  disagrees with tcell on one emoji kind: it draws an emoji + skin-tone
  modifier (`👍🏽`) four columns wide where tcell gives two, so what follows it
  looks overwritten. `❤️`, flags, ZWJ sequences, CJK and combining marks agree
  — test cluster alignment with those.
- **Database** — a real SQL Server, not a mock (details not in the repo; ask).
  Create throwaway objects, exercise the real write, drop them — never mutate
  pre-existing ones.
- **Subtle fix** — A/B against a kept pre-fix binary: old reproduces, new
  doesn't.

Tests assert an outcome, not "nothing panicked". Mutate the covered code and
confirm the new test fails.
Cancel at an actual driver/read boundary and assert the caller's result.
Never synchronize a fixture by counting `Context.Err` calls: pool prologues
and SQL watcher goroutines can make those calls in a different order.

Match fake catalog state to SDK invariants; impossible fixtures are not bug evidence.

## Driving the TUI under tmux

Notes on top of the basics above (tmux 3.6). No SQL Server is needed for editor
or dialog behaviour.

### Setup and side effects

- Start-up and quit write no config (`config.Save` runs on a successful connect
  or an options change), except that start-up saves once when `config.json`
  holds a password sealed under a pre-`v4:` format (`Config.NeedsReseal`).
- Live-test the Connect dialog under a scratch config
  (`tmux new-session ... -e XDG_CONFIG_HOME=<scratchdir>`): a connect writes
  `config.json`, and one with Remember Password unticked removes that entry's
  stored password. To check that an old sealed password still decrypts, copy
  both `config.json` and `gossms.key` in. A hand-written `config.json` spells
  `encrypt_mode` as a string (`"mandatory"`); `encrypt` is the legacy bool. A
  type mismatch defaults that one value (keeping a `.corrupt-<time>` copy); a
  syntax error starts empty, which looks like a broken History pane.
- The Connect dialog opens at start-up and eats every key and click, and a
  `head -8` capture doesn't show it. Send `Escape` first.

### Keys

- `S-Left`, `C-n`, `F10`, `Enter` work. Shift+Tab is `BTab`; `Backtab` types
  the letters. `BTab` sends only legacy Backtab: for KeyTab+ModShift write
  CSI-u `\033[9;2u` into the pty-proxy FIFO.
- A bare `;` in `send-keys -l` is swallowed by tmux's parser, silently.
  `send-keys -l '--'` sends nothing: use `send-keys -l -- '-- '`.
- The first character of a `send-keys -l` burst is sometimes dropped: capture
  the field and check it. Clear a field with `Home` then `Delete`; a run of
  `BSpace` can stop short.
- `C-Tab` arrives as `Tab`, and `C-S-<letter>` as `C-<letter>`: use the F10
  menu or a click.
- A menu bar left highlighted after F10 navigation eats keys: `F10`, `Escape`.

### Mouse and clipboard

- `send-keys` does not deliver mouse events. Run the binary under a pty proxy
  in the pane (`pty.fork`, `select` over stdin, child and a FIFO, forward
  SIGWINCH) and write SGR sequences to the FIFO: `\033[<B;COL;ROWM` press,
  `\033[<32;COL;ROWM` held motion, `...m` release. B: 0 left, 2 right, 64/65
  wheel, 35 hover. COL and ROW are 1-based. Keys still go through `send-keys`.
- Keep FIFO bursts to a few hundred events: 1,600 wheel events deadlocked the
  single-threaded proxy, which looks like an app hang (`App.draw` stuck in
  `devTty.Write`). The wheel moves the results grid one row per tick.
- tmux does not answer an OSC 52 read in a detached session, so Ctrl+V does
  nothing: have the proxy reply to `ESC]52;c;?` with
  `ESC]52;c;<base64>ESC\`, writing on a thread. `new-session -e PATH=...` does
  not hide xclip; put `/usr/bin/env PATH=/nonexistent` in the command.

### Finding click positions and reading the screen

- Compute columns with Python's `line.find()`, not awk's `index()`, which counts
  bytes. Click a couple of characters into the target.
- The Details pane repeats Object Explorer names: match only the left pane's
  columns and require `[+]`/`[-]`.
- In a `-e` capture, `48;2;0;122;204` is focused and `48;2;0;86;153` selected
  but unfocused. A DataGrid draws its cursor row even without form focus.
- Capture through row 45 or more: dialogs start around row 10, and context
  menus draw near the click and are taller than they look.

### Menus, tree and grids

- F10 pre-highlights the first item (File > Connect is `F10`, `Enter`). A
  right-clicked context menu hovers nothing (`Down`, `Enter`); a key-opened one
  starts on its first item. Prefer `Ctrl+Space` / Shift+F10. Dividers are
  skipped.
- A tree node toggles only on a click in its `[+]`/`[-]` columns
  (`inner.X+Depth*2`..`+4`); elsewhere it selects. Keyboard is more reliable.
- A grid with `SetCellCursor(true)` and `OnActivateCell` activates on a single
  click; `Home`, `Right`, `Down`, `Enter` is the keyboard fallback.

### Property sheets and dialogs

- Focus starts on the page list; `Tab` goes to the form, then to the button
  row. Up/Down don't reach a grid without a `Tab`.
- In a `Form`, Up/Down equal Tab/Backtab unless the focused row consumes them.
  A `StaticRow` is a Tab stop. A focused grid or editor row hands Up/Down on at
  its first or last row.
- Don't count Tabs to a `ButtonsRow`: capture `-e` after each and find the
  focus colour before the label. Left/Right there change the focused button.
- `PropertySheet` takes F5 first, so an F5 meant for the editor refreshes an
  open dialog. After Script Changes the dialog gets no keys until clicked.

### Connect dialog

- From 97 columns it has a History pane, and opens focused there: Enter
  connects. `Ctrl+PgUp`/`PgDn` switch its two tabs.
- Ring: history, server, auth, user, password, remember, tenant ID, client ID,
  database, encrypt, trust, host cert, extra properties, theme. Greyed fields
  are skipped: History to Server is 1 Tab, Server to Password 3.
- The port is part of Server Name (`host,1500`). Enter on a checkbox toggles
  it. Trust Server Certificate is off by default.
- The button row (Delete, Profile...; New, Connect, Cancel) is one Tab past
  either end of the ring; Backtab, arrows, Enter is more reliable than clicking.
- `F4` opens a dropdown. `send-keys` can't type `;`, so use `&` in Custom
  Properties.

## Blocking workload

Whenever a requested live verification needs blocking sessions (Activity
Monitor's Block tab, blocking trees, wait/resource hints or SQL previews),
run `todo/sql/workload-with-blocking.yml`. It is the canonical SQL fixture,
not disposable scratch: do not generate replacement scenarios. It contains
SQL data, not a standalone executable; a runner must parse it and execute its
statements over persistent database connections.

- Use the explicitly selected profile, database and platform; ask if they are
  missing. Verify the actual database before setup. Never start this workload
  as part of ordinary tests or merely because this document was loaded.
- Choose a fresh safe identifier for `{{prefix}}`. Create only this run's
  objects; never reuse, modify or drop pre-existing objects. Record the prefix,
  successfully created tables, session IDs and how to stop the runner.
- Follow the YAML's execution order: all setup before holders, then waiters.
  Include `platform_specific.sql_server_and_azure_sql` on SQL Server/Azure SQL
  Database; skip that entire block on Fabric Warehouse, including its cleanup.
  Substitute only the prefix and this run's positive numeric session IDs;
  do not rewrite SQL, add hints or change database isolation.
- Keep one connection per session name, reusing it across holders and waiters.
  Execute each session's statements in order. Start a waiter's final query
  asynchronously, establish whether it blocked or completed, then start the
  next waiter without waiting for a blocked query to return. Never query a
  busy connection or retry a completed write.
- Disable statement/read timeouts for intentionally blocked commands,
  including the driver's connection/read timeout; retain a finite dial
  timeout. Keep the runner and its connections alive until an explicit stop
  request. Do not automatically COMMIT, ROLLBACK or stop after verification.
- Use the supplied verification query and record actual blocking edges, wait
  types and resources. Check the multi-level chain and OBJECT/KEY goals;
  `possible_waits` and conditional cases are guidance, not guarantees under
  every engine, isolation level or lock queue.
- On an explicit stop request, cancel and drain pending commands, ROLLBACK
  every session, then run only the applicable cleanup for tables successfully
  created by this run. Verify cleanup without disturbing other workloads.
  Run cleanup on a fresh connection, not a long-idle setup one: Fabric
  Warehouse closed idle sessions (holders included, rolling them back) after
  about 15 minutes, so a long-lived run must keep idle sessions alive.

## Verification rules

**Grid/detail tests use actual compositions.** Cover the original held child
through source replacement, resize/hide/deactivation and a popup-owned release;
then assert the first fresh action works. A wheel during an older held gesture
must not scroll a newly opened popup; prove a fresh wheel can scroll after release.
Readout drawing and scrolling must
share the same identity/width cache. Verify rendered record, width and edited
content, not only projection call counts. Use real cell bounds, not centered header
text, for ordered-grid assertions. After moving, assert typed detail settings
follow the item, widths and selected cells survive, and first/last moves are
inert. Distinguish populated offline Agent/Mail fixtures from live acceptance.

**Manually dispatched events still need frame synchronization.** Call
`a.modals.Sync()` between events after showing or hiding a dialog; `Top()` reads
the cached stack. Drawing-only screen fixtures may not implement `Fini`: use a
teardown-capable screen, or test quitting through the unsaved-changes confirmation.

**A dialect-adapted SQL test does not validate T-SQL syntax.** Parse the original
batch with Microsoft's ScriptDom or run it on the target engine too. DuckDB
accepted the unquoted `offsets` alias that Fabric rejected (error 156).

**A doc-link exemption ships with the document it excuses, never before.**
`exemptSource` in `internal/tui/doc_links_test.go` checks each path exists, so
an early entry breaks `TestNoDanglingDocReference` on `main`.

**Build the exact executable you launch.** A temporary verification build does
not update the repository's `gossms.exe`. Check its path and timestamp before
launching it; never replace a binary while the user is still running it.

**Verify a mouse test's target, not just its label.** A tab's full label may be
clipped there but repeated in its panel title; confirm the tab row before clicking.
Use reconstructed terminal-cell positions, not string offsets, when wide glyphs
precede a mouse target or asserted cell.

**Verify the actual field caret and visible text.** InputField draws a styled
block, not a terminal caret. Use a filter marker shorter than the input width.
A scrolled prefix disappearing does not prove that the field cleared.

**Reconstruct terminal frames before asserting captured text.** ANSI output is
incremental: stripping escapes can omit unchanged letters or match an old frame.
Use a terminal emulator and assert page content, not a tab label present on both pages.

**Verify the actual palette, not its test label.** Private config files use numeric
`theme` values (0 Dark, 1 Light, 2 Midnight Blue, 3 Midnight, 4 Classic,
5 Norton), not display names. Assert rendered colors before theme-specific
interactions. Also change the palette through Options while a populated readout
keeps its selected record. Verify its text and semantic styles after both changes.

**Batch-write refreshes cover every selected kind, not the first row.**
A Keys folder starts with PK/unique keys before FKs, but a header sort can put
an FK first. Drive that sort and the actual mixed delete; assert all backing
catalog caches are invalidated together, without repeated refetches.

**Immediate Properties buttons bypass Apply.** Exercise their real buttons
and check Details invalidation even if the showing closes or is replaced before
completion. Dropping obsolete page updates must not drop a completed write's
cache invalidation; scripts and ordinary failures must leave the caches alone.

**Static checks are part of "done", not of a tag.** Both run clean today; keep
them clean (`go install honnef.co/go/tools/cmd/staticcheck@latest`,
`golang.org/x/tools/cmd/deadcode@latest`):

- gossms: `staticcheck ./...` and `deadcode -test ./...`. A test helper
  either finding names is usually a lost assertion, not just litter — check
  `git log -S` for whether a test once called it before deleting it (the
  2026-11-11 pass found a view-reorganize case that read its result and never
  checked it).
- gosmo and tuikit: `staticcheck ./...` only. `deadcode` lists exported
  library surface and the unexported helpers only it reaches
  (`schedulerGroupSizes`) — kept deliberately, not a cleanup list.

**tuikit's tests run in `~/go/tuikit`, not here.** It is its own module since
2026-11-12, so gossms's `go test ./...` compiles the tuikit packages it
imports but runs none of their tests. A change to tuikit is `go test ./...`
(and `-race` where it applies) inside `~/go/tuikit`, then gossms's suite, then
the built gossms binary.

**The race detector is part of "done" for anything that crosses goroutines.**
Nearly every UI result reaches the event loop through `postAndWake` from a
goroutine, so a change touching `safego`, `postAndWake`, `latest`, a channel,
or state a callback shares with a loader runs `go test -race -count=1` on the
packages it changed (gosmo: on `retry.go`, the pool, `gosmotest`). The whole
`go test -race -count=1 ./...` runs before a tag (below) and in the release
workflow's test step: about 6 minutes for gossms, 2 for gosmo (2026-11-11,
both clean). `-race` needs cgo; `CGO_ENABLED=0` makes it refuse to run, so the
workflow sets `CGO_ENABLED=1` for that step only — the shipped binaries stay
no-CGO.

**gosmo's live suite: run what the change touches, not the whole suite.**
The full `livedb` run takes about 16 minutes per instance (313 tests, serial,
several waiting on server timers). After a change, name the affected tests
with `-run '^(TestLiveA|TestLiveB)$'` — the ones that call the changed code,
plus any a plan names (`TestLiveVersionSweep` for a version gate). The
fake-backed `go test ./...` still runs whole; it takes seconds. For a broad
check, `go test -tags livedb -short` skips the dozen tests over 15 s
(`skipSlowInShort`). A full run without `-short` is for a tag. On several
instances, run them at the same time: they are separate servers.

**A live dry-run fidelity check needs its own event session.** `xevent
capture` leaves out every `goSSMS - CLI` connection, so it cannot watch
another gossms command. Create a session filtered on `client_app_name =
N'goSSMS - CLI'` with `sql_batch_completed` and `rpc_completed` only (gosmo
sends most writes through `sp_executesql`, so the statement is the RPC's
text, with its `@pN` bound after it). Adding the statement events floods the
ring buffer: `sp_updatestats` alone pushed its own batch out. Read
`target_data` into an `xml` variable before shredding it, or the read
outlives `--timeout`. Leave out the reads around the write: connect-time
reads, the pre-2019 `BackupDirectory` registry read, `RESTORE HEADERONLY`.

**After a lexer or parser change, fuzz it:** `go test ./internal/sqltext
-run XXX -fuzz FuzzLexer -fuzztime 60s -fuzzminimizetime 0`, likewise `FuzzScope`
in `./internal/tui/sqlparse` (their seeds run in plain `go test`; without
`-fuzzminimizetime 0` the minimizer stalls them). A change to either T-SQL
lexer — `sqltext.Next` or gosmo's `tsql.Spans` — also gets `-fuzz
FuzzLexersAgree` in `./internal/sqltext`: `internal/cli/safety` classifies with
one and unquotes with the other, so they must find the same comments, literals
and quoted identifiers. A crasher is a bug to fix,
and its `testdata/fuzz/` file stays as the regression seed. A Format Document
formatter change gets the same with `FuzzFormatSQL`/`FuzzFormatXML`/
`FuzzFormatJSON` in `./internal/format` — five minutes for SQL: its first
eight bugs (a `go` identifier left alone on a line, `\f` read as a blank by
the GO rule, a label seen through a comment) each took the fuzzer under two.

**`waitAndDrain` runs one callback, not "everything".** It returns after the
first queued UI callback, and the order goroutines post in shifts under
`-race`. When an action posts more than one (Apply's page reloads plus a node
reload, a showing's several loads), wait on the outcome with
`drainUntil(t, a, cond, what)` instead — two `-race`-only flakes came from
this.

**Wait for a background write's result, not for its file.** On Windows
`os.Stat` sees a file that `fileutil.WriteAtomic` is still renaming, and opening
it then fails with a sharing violation. Poll the callback's outcome (the status
text) before reading the file.

**Opening a Properties dialog starts its first page's load on a goroutine**,
even in a test that never looks at the page. Script its reads (or fail them
all with a catch-all rule) and wait for the load to finish
(`len(a.propDialog.pageRuns) == 0`). Left running against a `gosmotest` server
with no rules, its read failed the test only when it beat the test's end:
`TestPropertiesApplyReloadsTheFolderListingTheObject` failed about 1 run in 20.

**With a Detail Browser installed, every selection starts a fetch** — and
`AddRoot` selects the server node, whose fetch ends on an unscripted
disk-volume read. Selecting another node cancels it, but not always before
that read: `TestSessionPropertiesApplyReloadsTheSessionsTargets` failed about
1 run in 300. Build the tree first, then set `a.detailBrowser`
(`newReloadTree`, `xeSavedTree`). A flake's stray read: hang a temporary
`OnFunc` rule on its text that logs `debug.Stack()` — the driver runs on the
caller's goroutine, so the stack names the load.

**A test package that can save config sandboxes `os.UserConfigDir` in
`TestMain`** (`internal/tui/main_test.go` sets `XDG_CONFIG_HOME`, `HOME`,
`AppData` to a temp dir). Without it, any `saveConfig` writes the developer's
real `config.json`. `TestOptionsApplySwitchesColorTheme` flipped the user's
theme to Light on every `go test ./...`. A per-test redirect sets all three
too — `scratchConfigDir` (`internal/config`), `scratchConfigHome`
(`internal/tui`), never `t.Setenv("XDG_CONFIG_HOME", …)` alone: that redirects
Linux only, and on Windows the `internal/config` tests saved synthetic
connections into the user's `%APPDATA%` config (issue #23). Find the config
directory through them, not by joining `"gossms"` onto the temp dir (macOS
nests it under `Library/Application Support`).

**Code that needs the Windows desktop (the clipboard) can't be driven over
ssh to win10cli**: ssh processes run in a non-interactive window station, not
the user's session. Build a test binary there (`go test -c`) and run it in the
user's session through a scheduled task — `schtasks /create /tn X /tr
"C:\src\run.cmd" /sc once /st 23:59 /sd 01/01/2030 /ru radu_ /it /f`, then
`schtasks /run /tn X` — with output redirected to a file. It works while the
session is disconnected and locked. `/create … /f` again to change the command
(`/change` asks for a password), and give `-test.timeout` and a minute or two
of start latency. Delete the task and files after.

**On win10cli the lock, config and audit tests are slow and flake first.**
`scripts/wintest.sh` runs `go test` there over ssh. An uncontended
`fileutil.WithLock`+`WriteAtomic` costs ~22 ms, contended ~52 ms
(`BenchmarkWithLock*`, i5-2500K), versus well under 1 ms on Linux — fsync, not
a bug. `internal/config` and `internal/cli/audit` (and gokit's `fileutil`,
whose own tests run in `~/go/gokit`) take 10–45 s there and are the first to
fail under full-suite load; rerun them alone (`scripts/wintest.sh test
-count=3 ./internal/config/ ./internal/cli/audit/`) before calling a failure
real.
`-race` cannot run there (no C compiler; `CGO_ENABLED=0`). Instrument
`WithLock` with stats only: reading the lock file opens a handle without
`FILE_SHARE_DELETE`, the holder's remove fails, and the probe manufactures
the very "locked" failures it is chasing (issue #56; it did, 20 of 20).

**A timing test over pure channels and timers runs in `synctest.Test`.** The
bubble's clock is fake, so a window holds exactly the ticks the schedule
predicts: assert exact counts and wait with `synctest.Sleep`, not a
`time.Sleep` poll loop (`internal/activity/collector_test.go`). Only for code
that does no real I/O — a goroutine blocked on a tty, socket or live server is
not "durably blocked", so screen and live tests can't move.

**"Give it time, then assert nothing happened" is `synctest.Wait()`, not a
sleep.** A too-short sleep never fails such a test — it passes without having
checked anything. In a bubble, `Wait` returns once every goroutine is blocked
or gone, so a post or a goroutine that should not exist has shown itself
(`safego_test.go`, `prop_dialog_pageruns_test.go`; the `gosmotest` server works
in a bubble). If the goroutine always posts and the post must be *ignored*,
`waitAndDrain` for it instead. A goroutine parked on a `sync.Mutex` is not
durably blocked, so `Wait` hangs on it (`clipboard_test.go` keeps its sleeps).

**Test trigger coalescing while a read is blocked.** A burst against an
immediate read can legitimately span several completed reads, even in synctest.

**A `-race`-only failure can be a stale build cache.** After a mutation check
edited and restored a file, `go test -race` kept failing on byte-identical
source (the race archive from the mutated file was reused). Run `go test -race
-count=1 -a ./...` (or `go clean -cache`) before believing it, and A/B by
copying files aside rather than editing in place.

**Before a tag**, in both repos (gossms and `~/go/gosmo`), on top of the
everyday build/test/vet:

- `go test -race -count=1 ./...` — clean in both as of 2026-11-11 (the
  race-detector paragraph above).
- `govulncheck ./...` (`go install golang.org/x/vuln/cmd/govulncheck@latest`).
  "Your code is affected by 0 vulnerabilities" is the bar; a module-level hit
  your code doesn't call (GO-2026-5932, x/crypto's openpgp, no fix) is noise.
- `go vet -tags livedb ./...`.

gosmo's write-retry rule is a test, not a sweep:
`write_through_read_test.go` fails when SQL handed to `query`/`queryRow`/
`queryRowScan` contains `EXEC sp_send/add/update/delete…` or an
`INSERT`/`UPDATE`/`DELETE` on a real table.

**A round-trip test proves two functions are inverses, not that either is
right.** Where load and write share parallel label/code tables (schedule
dropdowns, permission states, any `items[]`/`values[]` pair) a fault cancels
out — swap two `weekdayBits` entries and Monday sets Tuesday's bit while
`populate`/`readFrequency` still agree. Pin by *name* (`"Monday"` ->
`gosmo.WeekdayMonday`), assert equal slice lengths, and pin the value reaching
the server (`agent_schedule_props_page_test.go` pins `@freq_interval`).

**A DSN test asserts what the driver parses**, not what gosmo writes — four
Entra methods shipped unable to connect because no test handed the string to
go-mssqldb. Build the connector (for Entra, the driver's parser and validator,
no dial) and assert on `msdsn.Parse(dsn).Parameters`. gossms's `toGosmoOptions`
tests go through `ConnectionString` → `azuread.NewConnector`.

**Drive a Properties page end to end with `internal/tui/gosmotest_bridge_test.go`
and `gosmotest_fixtures_test.go`.** `gosmo.NewServer` takes a caller `*sql.DB`; the harness
gives `newGConn` (a `*db.ServerConn` over a `gosmotest` server recording every
statement; the `fakeResponse` fixtures in `gosmotest_fixtures_test.go` script it),
`loadPageG`,
and `textRow` (address a form by label). Example:
`database_props_files_page_test.go`. The `gosmo.WithScript` harness doesn't
work here — `load` and `apply` start with a by-name read, and `WithScript`
intercepts writes only. Rules, each from a test that passed for the wrong
reason:

- **Drive rows with `Edit`** (`editText`/`editSelect`/`editRadio`/
  `toggleByName`), never `SetValue`/`SetSelected` — those move the dirty
  baseline, so apply skips the row.
- **Address rows and cells by name, never index** — pages read grids back
  positionally, so an index test agrees with a misaligned page.
- With a filtered or pending-removal subset beside the full list, make *two*
  edits — they diverge only after the first.
- **Act on an object that isn't first in its list** — a page ignoring the
  selection passes on row 0.
- **Scope a `fakeResponse` with `db:`** when a query runs in several databases,
  or all answer alike and misalignment is invisible.
- **Scope by-name reads with `arg:`, placed *before* the list read** —
  responses match by substring in order, and `DatabaseByName`'s query also
  contains `FROM sys.databases`.
- **Assert with `StatementsIn(db)`, not `Statements()`,** for database-scoped
  writes (the bare `USE` is stripped); pair with `assertNoStatementsIn`.
- **Both return the statement with its `@pN` bound** (`Query.Bound`), as
  gosmo's observer shows it: gosmo binds every Agent procedure's strings, so
  the raw text says only `@job_name = @p1`. `Reads` is raw — check a read's
  values with `ReadArgs`.
- `eachDatabase` (`db_scan.go`) and gosmo's `userMappingsIn` skip a database
  whose read fails, so an under-scripted fake gives an empty grid and a no-op
  apply. Assert rows loaded first.
- **A fake row that carries a gosmo key spells it through gosmo's helper**
  (`probeKey`, `gosmo.DatabaseSecurableKey`), never by hand — a hand-spelled
  key goes stale when gosmo's format changes, and "gossms builds no key
  literal" missed exactly these fixtures (review plan T26).

The harness shows the page asked the right things and built the right request —
never that the T-SQL is valid. Statement text is gosmo's tests; acceptance is a
live run.

**Every command-line group runs real gosmo over `gosmotest`.**
gosmo's exported fake driver answers each query from the first rule whose
text it contains, with a database read's transport stripped (`Query.Database`
says where it ran). `internal/cli/object_server_test.go` is the server: its
rows are positional, column for column in gosmo's SELECT order, each read's
built by one encoder (`columnRow`, `indexRow`, `statisticRow`, …), so a gosmo
change to a query's shape or scan fails the CLI test — a hand-written fake
of the gosmo method would pass it. A query no rule answers fails the test naming the query;
add a rule, don't loosen the match. Rules answer in registration order, so
a group whose reads overlap another's registers its more specific rules
first (`newObjectServerWith`; `script_server_test.go` is the example).
The row encoders are `internal/cli/clitest`'s, shared with package `cmd`'s
tests, whose `catalogServer` (`cmd/catalog_server_test.go`) answers the
resolution and table/view reads for a handler tested there (the dry-run
fidelity harness's `data import` case); `storageServer`
(`cmd/db_storage_test.go`: the databases and HAS_DBACCESS, under the
files, space, log-usage and table-sizes servers), `secServer`
(`cmd/security_server_test.go`), `maintServer`
(`cmd/maint_server_test.go`) and `monitorServer`
(`cmd/monitor_server_test.go`) build on it the way `scriptServer` builds on
`objectServer`. A list read answers in the query's ORDER BY, as the
server would — a fake's insertion order hid what the user sees — and a
filtering read applies its WHERE or HAVING. Their writes go to gosmotest
too: the server's write rule (`applyWrite`) records each statement as
sent, applies what it states to the server's fields — so the read after
it sees the change — and fails it as the test asks; tests assert the
statement text, not a fake's arguments. gosmotest answers a BACKUP or
RESTORE that reads progress messages (`Query.Messages`) as a message
stream, and a bulk load as one `INSERTBULK` Exec per row. Package `cli`'s
`dbFake` (`db_test.go`) serves `db list`/`db info` and `agent context`,
whose permission probes it answers through `clitest.ServerCapabilityRows`
and `DatabaseCapabilityRows`: a probe gosmo returns always carries its role
map, so "unprobed" is a failed probe, never a nil map.

## Version support

Target: SQL Server 2016 SP1+ (`CREATE OR ALTER` in `procedure.go`,
`scripter_module.go`, `internal/activity/proc.go`). Live on-prem majors: 13
(`win10cli\SQL2016` SP3), 14 (`win10cli\SQL2017`), 17. 15/16 cannot run here:
argued from docs, pinned by tests. MI: `docs/decisions.md` § Azure SQL Managed
Instance.

Run `TestLiveVersionSweep` (`~/go/gosmo/live_versionsweep_test.go`) on the
oldest instance after any query change; `go test ./...` will not catch a missing
column. Expected refusals: all on-prem refuse the 7 Azure-only reads; 13 also
refuses six 2017+ reads with `ErrUnsupportedVersion`. Compare failures, not call
totals, and check the `call` labels were reached. Per-column gates:
`~/go/gosmo/OPEN-THREADS.md` § Version support.

## Environment: what the instances can and cannot do

- win10cli cannot be an AG replica (no HADR/clustering); don't add it to AAG1.
  It can host endpoints, certificates, principals and grants, so Add Replica's
  Connect can read a real endpoint there.
- win10cli is deliberately ubusql1's mirroring peer (certificates, login/user,
  endpoint `AGEP` on 5022, matching `win10cli_*` objects on ubusql1). Leave it.
- `xp_cmdshell`: on on win10cli, impossible on ubusql1/2 (Msg 15392; use ssh).
  Linux still lists it, so `xpCmdshellRow` tests `ServerInfo.Platform`.
- Live AG test teardown (and pre-create) runs `DROP AVAILABILITY GROUP`, so
  `-liveag-create-name` drops groups; it refuses any cluster type but NONE.
- `TestLiveAvailabilityGroupOperations` skips Drop and RemoveReplica on AAG1.
- No instance has a case-sensitive server collation. To run on one (all pinned
  offline):
  - Login-database retarget (`connection_retarget.go`): connect with
    `Database: "sales"` beside `Sales`, drop `Sales`, `InitialDatabase` stays
    `sales`.
  - Format Document keyword case (run live only in a CS database).
  - V11.
  - `Database.BackupRefusal` on a `DatabaseRef`: differential/log backups of
    user databases `TempDB` and `Master` go through.
  - CLI, connected to `sales`: `security grant CONNECT --on DATABASE::Sales` is
    refused; `db drop Sales` is not refused as current nor blocked by an AG
    holding `sales`.
  - CLI, `Sales` and `sales` backed up: `maint backup-history sales --last`
    reports `sales`; `--all` lists `TempDB`; `maint restore MASTER --from …
    --dry-run` is not refused as master; `restore Sales` while in `sales` is not
    refused; `restore sales --with-move` onto a `Sales` file is refused;
    `restore sales --verify-only` of a `Sales` set warns.
- SQL database in Fabric (EngineEdition 12) never connected; gosmo treats it as
  Azure and `IsDatabaseScoped` from docs alone. Ask Jovan Popovic (Fabric DW
  author). Connect, run `TestLiveVersionSweep`, walk Object Explorer
  (`docs/decisions.md` § By design, Explorer), then check `gossms maint
  index-rebuild --online`, the no-`--index` form with and without
  `--reorganize`, and OE Rebuild All Indexes (table, indexed view). If Fabric
  accepts `ALTER INDEX ALL`, drop the per-index expansion.
- Fabric Warehouse vs Synapse serverless is told apart by hostname
  (`detectFabricDW`), so an aliased Synapse pool reads as Fabric. With Jovan
  Popovic: confirm EngineEdition 11 and compare `DATABASEPROPERTYEX(DB_NAME(),
  'Edition')` and `@@VERSION`; if they differ, test those and keep the hostname
  as fallback.
