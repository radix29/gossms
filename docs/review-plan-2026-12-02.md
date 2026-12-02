# Review plan — gossms, gosmo and tuikit (2026-12-02)

Review of gossms `3cf4c01`, gosmo `38a4b62` and tuikit `2168df4` for bugs,
inconsistencies, optimizations, simplifications and architecture. Nothing
below is in `docs/open-threads.md`, `~/go/gosmo/OPEN-THREADS.md` or
`docs/decisions.md`. Back-compatibility breaks in gosmo and tuikit are allowed;
W5 takes one.

## What was run

- `go vet`, `staticcheck`, `deadcode -test`: all three clean. tuikit's 28
  deadcode entries and gosmo's `QSStatistics` are exported library API that
  gossms reaches, so they stay.
- `go test ./...`: green in all three.
- Every fuzz target (18, across the three repos) for 60 s each: no failures.
- tuikit's monkey tests far past their usual seed counts, via `go test
  -overlay` (no repo edits): editor 12,000 seeds (normally 300), data grid
  6,000 (150), input field 20,000 (500). All clean.
- `go test -race -count=1 ./...`: clean in all three repos.
- The CLI safety classifier, probed with about 120 adversarial statements
  (labels, implicit EXEC, aliases, rowset functions, CTEs, Service Broker
  verbs, quoted keywords). Write targets resolved correctly in every case. The
  two classifier findings are below (W1 and W4).
- The external contributor's recent merges, which have had the least review,
  were read line by line: gossms `deaca97`, `f373c77`, `c801bc5`, `a5e9990`,
  `07a19f4`; gosmo `632a2c7`, `6a0207b`, `407c32d`, `5e17942`.

## Findings

| ID | Repo | Kind | Severity | Summary |
|----|------|------|----------|---------|
| W1 | gossms (+ gosmo helper) | bug: safety check can let a cascade through | high | `--max-rows-affected` cannot see a cascading foreign key on a table the login cannot see, yet passes the write instead of refusing it |
| W2 | gosmo | bug: resources | medium | On Azure SQL Database, every database you browse gets its own connection pool that is never closed. The `MaxOpenConns`/`MaxIdleConns` limits apply per pool, so the totals grow with each database |
| W3 | gosmo | inconsistency | low | The Entra credential cache folds the tenant's case but not the client ID's or user's, so a case-only difference starts a new sign-in (the same kind of bug `407c32d` fixed) |
| W4 | gossms | bug: output | low | The classifier's `Statement.Object` names the wrong thing: `FROM` for `RESTORE HEADERONLY`, `ALL` for `ALTER INDEX ALL`, an alias for `UPDATE x … FROM dbo.t x`, the index rather than the table |
| W5 | tuikit + gossms | simplification / consistency (breaking change) | low | Icons: `TreeNode` carries both `Icon rune` and `IconText string`, the completion popup's `rune` cannot carry the emoji variation selector, and gossms keeps a hand-maintained list of which icons need it |

---

## W1 — `--max-rows-affected` lets a hidden cascading foreign key through

**Status (2026-12-02): done, uncommitted.** Cascade confirmed live as a login
with no permission on the child. The probe differs from Fix 1 below: database
`VIEW DEFINITION` alone refused `db_datareader` logins (which see every key)
and missed a `DENY VIEW DEFINITION` on the child. gosmo's
`ReferencingForeignKeys` now returns `complete`, from `TableHasForeignRef`
(counts hidden keys) plus any visibility-giving database permission and no
matching `DENY` in `sys.user_token`.

### Symptom

`gossms query run --allow write --max-rows-affected 10` is documented as
failing closed (`docs/cli.md` § Transactions: "a name the login cannot see
… [is] refused too"). For each `DELETE`/`UPDATE`/`MERGE` target it refuses
the write when an enabled foreign key referencing the target has an action
other than `NO ACTION`. It finds those keys with gosmo's
`Table.ReferencingForeignKeys` (`internal/cli/cmd/query_writes.go:234`),
which reads `sys.foreign_keys`.

Metadata visibility applies to `sys.foreign_keys`: a key shows only when the
login has a permission on the key's *own* (referencing) table. Take a login
with `DELETE` on `dbo.Parent` and no permission on `dbo.Child`, where
`dbo.Child` has `FOREIGN KEY … REFERENCES dbo.Parent ON DELETE CASCADE`. The
key is invisible, `tableReasons` finds nothing, and `DELETE dbo.Parent WHERE
id = 1` passes the limit with `(1 row affected)`. Meanwhile the cascade
deletes every child row. As far as I know, SQL Server does not check
permissions on the referencing table for a cascade. Confirm that live before
fixing (see Verify).

This also contradicts the documented promise, since the check claims to fail
closed. Triggers are not affected: a trigger lives on the target itself, and
the login has a permission there.

### Fix

1. **gosmo**: give `Table` one way to say whether its referencing keys are
   fully visible. Reuse the probe `scripter_table_notes.go:96` already makes
   (`d.HasPermission(ctx, "VIEW DEFINITION")` at database scope; it covers
   CONTROL, db_owner and sysadmin by implication). The API can break, so
   prefer `ReferencingForeignKeys(ctx) ([]*ForeignKey, complete bool, error)`,
   or a separate `Table.ReferencingKeysVisible(ctx) (bool, error)` if
   changing the signature touches too many callers (`gossms` has one).
   Document under `ReferencingForeignKeys` that the list is limited to keys on
   tables the login can see.
2. **gossms** `tableReasons` (`query_writes.go:216`): for `DELETE`, `UPDATE`
   and `MERGE`, when the keys are not provably complete, add the reason
   "foreign keys referencing <table> on tables the login cannot see are not
   visible (needs VIEW DEFINITION on the database)". That gives BLOCKED, exit
   7, the same path as every other reason. Skip `INSERT`, which cannot
   cascade.
3. **Docs**: `docs/cli.md` § Transactions. Add the new refusal to the
   fail-closed list, and give the hint: grant `VIEW DEFINITION`, or run with
   `--transaction rollback` first and check the child tables.

### Verify

- Live on win10cli (a disposable database): a login with `DELETE` on the
  parent table only, and a child table with `ON DELETE CASCADE`. First
  confirm the cascade runs as that login (if SQL Server refuses it, the
  severity drops to "the server refuses anyway" and the fix only improves the
  message). Then `query run --max-rows-affected 1` before the fix (passes)
  and after (exit 7, naming the reason); grant `VIEW DEFINITION` and see it
  refuse for the visible cascade instead.
- Offline: a fake-driver test where the probe answers 0, pinning the reason
  text.

---

## W2 — Azure SQL Database: per-database pools are never closed, and their limits add up

**Status (2026-12-02): done, uncommitted (gosmo, plus a gossms comment and
V10).** As planned, with one addition: `databasePool` now returns a release
func (a lease), so an LRU-retired pool closes only when its last user lets
go — otherwise a caller between `databasePool` and `pool.Conn`, or in
`withRetry`'s next attempt, found it closed. Invalidation hooks
`leftLoginDatabase`, which every drop/rename/detach path already calls.

### Symptom

`632a2c7` added `Server.databasePool` (`gosmo/connection_database.go`): on a
database-scoped engine each `Database` other than the login database gets its
own `*sql.DB`, created on first use and held in `s.databases.pools` until
`Server.Close`. In gossms every pool gets `MaxOpenConns 20 / MaxIdleConns 10`
(`internal/db/connection.go:37`), so:

- browsing N databases on one logical server can keep up to `10 × (N+1)`
  idle sessions for `ConnMaxIdleTime` (5 min) and open up to `20 × (N+1)`.
  Azure SQL Database caps sessions and workers per database, and the low
  tiers' caps are small;
- a pool for a database since dropped or renamed is kept, and its next use
  fails at login instead of saying the database is gone;
- `NewServer` callers and the docs say nothing about the limits multiplying.

Related: inside `InTransaction` on such an engine, `withConn`/`query` switch
with `USE` (`database_conn.go:36`, `d.use` at :234). Azure SQL Database
rejects that with Msg 40508, and the transaction is marked lost with a raw
server error rather than a gosmo refusal.

### Fix

1. Cap the secondary pools. Give each one `MaxIdleConns = min(opts.MaxIdleConns, 2)`
   and a short `ConnMaxIdleTime` (say 60 s; nothing is pinned to these
   sessions, `procRead`/`execIn` never leave a session elsewhere), and keep
   at most K pools (say 8), closing the least recently used. The login pool
   keeps the caller's settings.
2. Drop the cached pool in `Database.Drop`, `Rename` and the detach path
   (key `NameKey(collation, name)`), so the next use opens a pool to the new
   name or reports not found.
3. Refuse a cross-database `USE` inside a transaction on a database-scoped
   engine up front: `unsupportedf("gosmo: %s: a transaction on Azure SQL
   Database stays in its database", …)` wrapping `ErrUnsupported`, before
   `d.use`.
4. Document in `ConnectionOptions.MaxOpenConns`/`MaxIdleConns` and
   `ARCHITECTURE.md` § the Azure paragraph that the limits are per pool and
   what the secondary pools get.

### Verify

Unit: a fake connector counting `Connect` calls (the pattern in
`connection_database`'s lifecycle tests); open K+1 databases and assert the
LRU pool is closed; Drop then reuse opens afresh. Live: none (no Azure SQL
Database in the estate, `docs/open-threads.md` § V-items). Record it as
unverified live there.

---

## W3 — Entra cache key folds the tenant's case but nothing else's

`gosmo/entra.go:573` (`entraConfig.key`) lower-cases `tenant` since
`407c32d`, but keeps `clientID` (a GUID), `user` (a UPN, case-insensitive in
Entra) and `allowedTenants` (joined in the caller's order) as given. The same
identity typed `User@Contoso.com` in one profile and `user@contoso.com` in
another, or a client ID pasted in upper case, makes a second credential and a
second browser or device-code sign-in, which is the symptom `407c32d` fixed for
tenants.

**Fix**: lower-case `clientID` and `user`, and lower-case and sort
`allowedTenants` before joining (`slices.Sorted`). The values handed to
azidentity stay as typed; only the key changes. **Verify**: extend
`entra_test.go`'s tenant-case test (`:162`) to the three fields; gossms's
`internal/db/entra.go` shares the gosmo cache, so it needs no change.

---

## W4 — the classifier's `Statement.Object` names the wrong thing

`Statement.Object` reaches users in `query classify`'s `object` column
(`internal/cli/cmd/query.go:246`) and in every refusal (`Statement.Describe`,
`safety/check.go:171`). Probed:

| Statement | `Object` now | Should be |
|---|---|---|
| `RESTORE HEADERONLY/FILELISTONLY/VERIFYONLY/LABELONLY FROM DISK=…` | `FROM` | empty |
| `ALTER INDEX ALL ON dbo.t REBUILD` | `ALL` | `dbo.t` |
| `ALTER INDEX ix ON dbo.t …`, `CREATE [UNIQUE] INDEX ix ON dbo.t`, `DROP INDEX ix ON dbo.t` | `ix` | `dbo.t` (or `ix ON dbo.t`) |
| `DISABLE/ENABLE TRIGGER tr ON dbo.t` | empty | `dbo.t` (or `tr ON dbo.t`) |
| `UPDATE x SET … FROM dbo.t AS x`, `DELETE x FROM dbo.t x` | `x` | `dbo.t`; `Writes` already resolves it |
| `DROP TABLE a, b` | `a` | `a, b` |

Class, reason and the write targets the limit check reads are all right. Only
the name shown is wrong.

**Fix** (`internal/cli/safety/classify.go`):
- `BACKUP`/`RESTORE` (:343): take an object only when the word after the
  leader is not `FROM`/`TO`/`DISK`/`URL`.
- `createAlterDrop` (:446): for `INDEX`, `STATISTICS`, `TRIGGER` (and `ENABLE`
  /`DISABLE TRIGGER` in `leaderRule`), read the `ON <name>` target and report
  `<name> ON <table>`; `ALL` reports the table alone.
- DML (:323): when `st.Writes` has one resolved target, report it as
  `Object` (the alias resolution is already done there).
- `DROP <type> a, b`: join every name.
- Add the table above to `classify_test.go`, and update `docs/cli.md`'s
  `query classify` row if it quotes an example.

---

## W5 — icons: one string field, one rule (tuikit breaking change)

Three overlapping mechanisms:

- tuikit `controls.TreeNode` has `Icon rune` *and* `IconText string`
  ("overrides Icon when nonempty", `treeview.go:22`). `textWidth`/`iconText`
  branch on both.
- tuikit `editor.CompletionItem.Icon` is a `rune` drawn with `PutRune`
  (`editor_completion.go:49`, `:703`), so it cannot carry U+FE0F. In Emoji style
  the same object types the tree shows as emoji (`🖥️`, `🛢️`, `🗝️`, …) show as
  text-presentation glyphs in the completion popup, from the same `nodeIcon`
  (`completion_candidates.go:578-586`, `completion_linked.go`,
  `completion_crossdb.go`).
- gossms `nodeIconText` (`tree_node_icons.go:62`) lists 17 runes that need
  U+FE0F by hand. Its test (`tree_node_test.go:14`) encodes the actual rule:
  every single-column Emoji-style icon except `▤ƒ🖧•`. A new emoji in
  `nodeKinds` must be added to both places.

**Fix**:
1. tuikit: `TreeNode.Icon` and `CompletionItem.Icon` become `string`
   (one grapheme cluster, drawn with `core.DrawText`/measured with
   `core.DisplayWidth`); delete `IconText`. The popup keeps its fixed
   2-column icon slot. Add a *Migrating* entry to `CHANGELOG.md`.
2. gossms: `nodeIcon` returns `string`, applying U+FE0F itself in Emoji style
   to every icon `core.RuneWidth` reports as one column, except the four text
   symbols (move the test's exclusion set into the code and make the test
   check the rule, not a copy of it). Delete `nodeIconText`.
3. Callers: `object_explorer.go:88`, `:511-515`, the completion providers, and
   tests that compare `Icon` to a rune.

**Verify**: tuikit `TestTreeViewIconTextLayout`/`…HorizontalScroll` adapted;
gossms `TestExplorerEmojiIconPresentation` over every `nodeKinds` entry *and*
the state substitutions (Fabric DW database, publication kinds, stopped
session, primary-key column), which the current test does not reach. Drive the
binary in tmux with Emoji icons: the tree and Ctrl+Space completion on a table
name show the same glyph, and the label columns line up.

---

## Recommended implementation order

1. **W1** (gossms, small gosmo addition). The only finding that weakens a
   documented safety guarantee. Confirm the cascade live first, since that
   decides the severity and the wording. One gosmo method, one gossms reason,
   one doc paragraph.
2. **W4** (gossms). Same package as W1 (`internal/cli/safety`) and the same
   docs page, so the CLI changes land together. No API change.
3. **W3** (gosmo). Three fields in one function plus a test. Independent;
   can go in any gosmo commit.
4. **W2** (gosmo). Larger: LRU and per-pool limits, invalidation on
   drop/rename, the transaction refusal, docs. Only unit-verifiable here;
   record the live gap in `docs/open-threads.md`.
5. **W5** (tuikit, then gossms). A breaking tuikit change that both repos
   must take in step through the `replace` directives; last because it is
   cosmetic and touches the most call sites.

Each step is its own commit (the user commits). Read `docs/testing.md` before
calling any step done; W1, W4 and W5 each need a run of the built binary.

## Checked and not raised

So nobody spends time re-deriving these:

- `query.Execute`/`Session` message loop, `cancelBatch`, max-rows cut and
  drain rules: correct as documented.
- `loop.Poster` wake coalescing and `Drain` at the top of every event:
  correct, including a full `EventQ()` (the next event drains).
- `fileutil` atomic write and stale-temp cleanup, `textenc`, password
  sealing (AAD v4 binds every field that changes where the password goes).
- `format.formatXML`'s side goroutine (recovered, buffered channel).
- gosmo SQL built with `%s`: every site formats a typed constant, an escaped
  literal, or `QuoteName`/`QuoteLiteral` output.
- gosmo `withRetry`/`AcquireConn`: retries cover acquisition and reads only.
- `deaca97`'s `after` hooks in `goPageActionOnce` and `applyFailed`'s
  cancelled-apply `saved()`: sound.
- Server roles' hidden owner is already an open thread in gosmo
  (`~/go/gosmo/OPEN-THREADS.md` § Server-role scripting).
- `internal/config/config.go` is at 901 lines. Per `CLAUDE.md`, that calls for
  a split only when a change lands in it; none of the above does.
