# Review plan — gossms, gosmo and tuikit (2026-12-03)

Bug hunt across gossms `7a8d612`, gosmo `a7c8ad4` and tuikit `2168df4`. The
three findings below are not in `docs/open-threads.md`,
`gosmo/OPEN-THREADS.md` or `docs/decisions.md`, and none repeats the
2026-12-02 review (W1–W5). Back-compatibility breaks in gosmo are allowed, and
B2 takes one: `NameKey` changes the keys it returns.

Two are confirmed live on win10cli (SQL Server 17, throwaway databases
`gossms_probe_trail` and `gossms_probe_edge`, both dropped). The third is
confirmed in the driver's source. A live repro needs a CLR assembly, which
needs the user's OK (see B1 › Verify).

Also read and found sound: gosmo's per-database pool leases
(`connection_database.go`, `database_conn.go`), the Entra key folding,
`ParseClock`/`ParseFormattedNumber`, the editor's search, undo and comment
toggle, `TreeModel`, `RecordReader`/`RecordWriter`, the GO splitter, `real`,
`money` and `datetime` cell rendering, and `Latest`.

## Findings

| ID | Repo | Kind | Severity | Summary |
|----|------|------|----------|---------|
| B3 | gosmo + gossms | bug: the safety check lets a cascade through | high | `--max-rows-affected` ignores graph **edge constraints** `ON DELETE CASCADE`. Live: a one-row node `DELETE` passed `--max-rows-affected 1`, committed, and silently deleted 5 edges |
| B1 | gossms + gosmo (driver bug) | bug: a panic | medium | A result column of a CLR user-defined type (anything but hierarchyid, geometry or geography) panics inside go-mssqldb's `ColumnTypeLength`. The query window shows "Execution stopped unexpectedly", the CLI reports a panic, and gosmo's `Statistic.Histogram` panics the same way |
| B2 | gosmo (+ gossms callers) | bug: name comparison | medium | `SameName`/`NameKey` treat `FG1` and `FG1 ` as different names, but SQL Server ignores trailing spaces in identifier comparison under every collation, BIN2 included. Pending-edit pages and `nameSet` checks let such duplicates through, and Apply then fails partway |

---

## B3 — `--max-rows-affected` ignores cascading edge constraints

### Symptom

SQL Server 2019+ graph edge tables can have an edge constraint with
`ON DELETE CASCADE`. Deleting a node then deletes every edge that references
it. Like a foreign key's cascade, those rows are not counted in `@@ROWCOUNT`,
and they are not foreign keys: `sys.foreign_keys` has no row for them, and
`OBJECTPROPERTY(node, 'TableHasForeignRef')` is 0.

`tableReasons` (`internal/cli/cmd/query_writes.go:216`) checks only triggers
and `Table.ReferencingForeignKeys`. `docs/cli.md` § Transactions promises that
the limit catches what the server's count leaves out, and that it fails
closed.

Live repro (2026-12-03, SQL Server 17):

```sql
CREATE TABLE dbo.Person (id int PRIMARY KEY) AS NODE;
CREATE TABLE dbo.Knows (CONSTRAINT ec_knows CONNECTION (dbo.Person TO dbo.Person)
                        ON DELETE CASCADE) AS EDGE;
-- 6 persons, 5 edges from person 1
```

`gossms query run … --allow write --max-rows-affected 1 -Q "DELETE dbo.Person
WHERE id = 1"` reports `STATUS: OK`, `ROWS_AFFECTED: 1` and `TRANSACTION:
committed`, exit 0. All 5 edges are gone.

The visibility hole W1 closed for foreign keys has the same shape here.
`sys.edge_constraints` follows metadata visibility of the *edge* table. A
login with `DELETE` on the node table and no permission on the edge table
cannot see the constraint, yet its cascade still runs. Unverified; see Verify.

### Fix

1. **gosmo** `table.go`/`edge_constraint.go`: add
   `Table.ReferencingEdgeConstraints(ctx) (ecs []*EdgeConstraint, complete bool, err error)`
   - **What it returns:** the edge constraints on other tables that have a
     clause whose `from_object_id` or `to_object_id` is `t`
     (`sys.edge_constraint_clauses`). Reuse `edgeConstraintSelect` with a
     `parent` predicate `IN (SELECT ecc.object_id … WHERE from = @p1 OR to = @p1)`,
     plus the edge table's schema and name in `extra`. Give `EdgeConstraint`
     `Schema`/`TableName` fields, set by this method only, as `ForeignKey` has.
   - **When `complete` is true:** never on a node table unless
     `referencingKeysVisibleProbe`'s `seesAll` is true. There is no
     `TableHasForeignRef` counterpart for edges, so "referenced by nothing"
     cannot be proven for a login that cannot see everything. A table that
     is not `IsNode` has no edges referencing it, so the list is complete
     and empty.
   - **Versions:** below `SQLServer2019`, return `nil, true, nil`. Graph
     tables exist on 2017, but edge constraints do not, so there is no
     cascade.
   - **Docs:** document the visibility rule on the method, as on
     `ReferencingForeignKeys`.
2. **gossms** `tableReasons`: for `DELETE` and `MERGE` on an `IsNode` table,
   check the referencing edge constraints:
   - add a reason for each enabled one with `DeleteAction == "CASCADE"`:
     "edge constraint [ec] on [dbo].[Knows] is ON DELETE CASCADE";
   - when `!complete`, add "edge constraints referencing … on edge tables the
     login cannot see are not visible (needs VIEW DEFINITION on the
     database)".

   `UPDATE` is exempt, because a node's `$node_id` cannot be updated.
3. **Docs:** `docs/cli.md` § Transactions. Name edge constraints next to
   foreign keys in the "server counts a write's own target only" bullet, and
   add the not-visible case to the fail-closed list.

### Verify

- **Live, BLOCKED:** on win10cli, rerun the repro above. Expect BLOCKED,
  exit 7, naming `ec_knows`.
- **Live, NO ACTION:** an edge constraint with `ON DELETE NO ACTION` passes.
  The server refuses such a delete itself (Msg 547), so nothing is hidden.
- **Live, edge constraint disabled:** expect the delete to pass.
- **Live, hidden edge table:** a login with `DELETE` on `Person` only.
  First confirm that it cannot see the constraint and that the cascade still
  runs as that login. Then expect BLOCKED with the not-visible reason.
  Grant `VIEW DEFINITION` and expect the cascade reason instead.
- **On 14 (SQL2017):** a node table deletes without the edge probe failing,
  because `sys.edge_constraints` does not exist there.
- **Offline:** a fake-driver test in `internal/cli/cmd/query_writes_test.go`
  pinning both reason texts.

---

## B1 — A CLR user-defined type column panics in the driver

### Symptom

go-mssqldb v1.12.0, the latest release, has this in `types.go:1586–1596`
(`makeGoLangTypeLength`):

```go
case typeUdt:
    switch ti.UdtInfo.TypeName {
    case "hierarchyid": return 892, true
    case "geography":
    case "geometry":    return 2147483647, true
    default:
        panic(fmt.Sprintf("not implemented makeGoLangTypeLength for user defined type %s", …))
    }
```

`database/sql`'s `Rows.ColumnTypes()` calls the driver's `ColumnTypeLength`
for every column eagerly. So any result set with a column of a user's own
CLR type panics in `rows.ColumnTypes()`. That includes
`SELECT * FROM dbo.Shapes` where a column is `dbo.Point`. The other type
hooks (`makeGoLangScanType` → `[]byte`, `makeGoLangTypeName`, precision and
scale) handle UDTs. Only the length panics.

Where it lands:

- **gossms** `newRowScanner` (`internal/query/executor.go:611`, the call at
  `:616`). This is every result grid and every CLI result set (both the
  retained and the streaming path).
  - **TUI:** `safegoRepair` recovers the panic and
    `QueryPanel.execPanicked` shows "Execution stopped unexpectedly — see the
    log for details". The rest of the script's results and messages are
    lost.
  - **CLI:** the panic is recovered in `internal/cli/cli.go` and reported as
    a crash, not as a SQL error.
- **gosmo** `histogramKeyTypeOf` (`gosmo/statistics.go:530`), reached from
  `Statistic.Histogram`. A byte-ordered CLR UDT column can carry statistics,
  so opening that statistic's histogram panics.

### Fix

There is no way to get the other columns' types once `ColumnTypes()` has
panicked. Pick one of these:

- **(A) Recommended now: turn the panic into an error.** Add a gosmo helper,
  for example `gosmo.ColumnTypes(rows *sql.Rows) ([]*sql.ColumnType, error)`.
  - It wraps `rows.ColumnTypes()` in a `recover` that matches only this
    driver panic: a string with the prefix `not implemented
    makeGoLangTypeLength`.
  - It returns an `ErrUnsupported`-wrapped error: "a column is a CLR
    user-defined type (dbo.Point) the driver cannot describe; select it as
    CAST(col AS varbinary(max)) or col.ToString()". The type name comes from
    the panic text.
  - Any other panic is re-raised.

  Use the helper in `newRowScanner` and `histogramKeyTypeOf`. `scanNext`
  already treats a `newRowScanner` error as an abandoned set: it records the
  error and the caller drains the set. So the batch's other results and
  messages survive, and the grid shows a normal error line.
- **(B) Later: fix it upstream.** Send microsoft/go-mssqldb a PR to return
  `(0, false)` (or the 2 GB max) for an unknown UDT instead of panicking.
  When it ships, bump the dependency. CLR UDT columns then render as hex,
  the bytes `[]byte` scans to, and (A) becomes a fallback that never fires.
  A `replace` onto a radix29 fork in the meantime is possible, but it means
  shipping a forked Microsoft driver in the Store build. Not recommended
  unless (A) proves insufficient.

### Verify

- **Offline:** a unit test for the recover helper with a
  `driver.Rows` fake whose `ColumnTypeLength` panics with the driver's
  message. Check that the error comes back and that any other panic is
  re-raised. Add a `query` package test (gosmotest fake) in which the second
  result set's types panic, and check that the first set and the trailing
  messages are kept.
- **Live: needs the user's OK.** `clr strict security` is 1 on win10cli, so
  `CREATE ASSEMBLY` needs `sys.sp_add_trusted_assembly`, a server-level entry
  to remove afterwards. `csc.exe` (.NET 4) is on win10cli for compiling a
  minimal `[SqlUserDefinedType(Format.Native)] struct Point`. `clr enabled`
  can stay 0, because selecting a UDT column returns bytes without running
  CLR code. Before the fix, show the panic in the TUI (tmux harness) and in
  `gossms query run`. After it, show the error line plus the other sets.
  Clean up: drop the database and remove the trusted-assembly hash.

---

## B2 — `SameName`/`NameKey` ignore SQL Server's trailing-space rule

### Symptom

SQL Server compares identifiers as `sysname` values with padding semantics.
Trailing spaces are ignored, under every collation including `_BIN2`. Verified
on 17 (2026-12-03):

- `CREATE TABLE [t ]`, then `OBJECT_ID('dbo.[t]')` finds it, and
  `CREATE TABLE [t]` fails "There is already an object named 't'".
- `ALTER DATABASE … ADD FILEGROUP [FG2 ]` beside `FG2`: Msg 5035, "already
  exists".
- `CREATE USER [u1 ]` beside `u1`: Msg 15023.
- `N'a' COLLATE Latin1_General_BIN2 = N'a '` is true. A trailing tab is
  significant.

`gosmo.NameKey` (`gosmo/collation.go:91`) maps names rune by rune and, on a
case-sensitive or binary collation, returns the name itself. So
`SameName(c, "FG2", "FG2 ")` is false under every collation.

Its doc lists the accent, kana and width gaps, but not this one. Trailing
spaces are also the likeliest of those gaps to come up in practice: a pasted
or hand-typed name, since `propsheet.Text` does not trim.

Consequences in gossms, all through the "duplicate under the collation" checks
that exist because a byte-wise `==` already shipped this class of bug
(`internal/tui/pending_edits.go` header):

- **Pending-edit pages.** Database Properties ▸ Filegroups, with `FG2` loaded:
  type `FG2 ` and Add. `edits.Listed` says no, so the row is added. Apply
  fails with Msg 5035, after earlier phases have run, and filegroup and file
  DDL cannot be rolled back. The same goes for the other `newPendingEdits`
  pages: job steps, Database Mail profiles and accounts, Resource Governor
  pools and groups, role members, extended properties, and so on.
- **`pendingNamesRefusal`.** Two new rows named `x` and `x ` pass. The second
  CREATE fails after the first one ran.
- **`nameSet`/`nameMap`** (`internal/tui/name_set.go`), used by the New
  dialogs' "already exists" checks: the same false "free".
- **gosmo's own uses.**
  - `databasePool` keys: `x` and `x ` get two pools for one database.
    Harmless, but it shows the key is wrong.
  - `SameName(opts.Database, name)`: the login database is not recognized
    under a trailing-space spelling.

### Fix

1. **gosmo** `collation.go`: `NameKey` trims trailing U+0020, and only
   U+0020 (not tabs, NBSP or U+3000; U+3000 under a width-insensitive
   collation is the existing width caveat), **on every collation**, before
   the case mapping:

   ```go
   name = strings.TrimRight(name, " ")
   if !CollationIgnoresCase(collation) { return name }
   ```

   `SameName` follows, because it is defined as `NameKey(a) == NameKey(b)`.
   Rewrite both docs. "On a case-sensitive collation the key is name itself"
   becomes "the name less its trailing spaces". Add the padding rule to the
   list of things `SameName` *does* model, with the BIN2 fact.

   This breaks back-compatibility: keys change for names with trailing
   spaces. A caller that used `NameKey(cs, name)` as the display name
   breaks. The doc already says the key is not a display form. Grep both
   repos for such misuse when implementing.
2. **gosmo** `CHANGELOG.md` (gosmo's, not gossms's): a Changed entry. Bump
   gossms's `go.mod` through the active `replace`; no gossms code change is
   needed. All 47 gossms call sites inherit the fix.
3. **gossms, optional:** trim trailing spaces from the name fields of the
   Add buttons (filegroup, file and similar). SQL Server would store `FG2 `
   with its space, which is almost never what was meant. Keep this separate
   from the gosmo fix, which is the correctness part.

### Verify

- **gosmo unit test:** `SameName` across `Latin1_General_CI_AS`,
  `Latin1_General_100_CS_AS`, `Latin1_General_BIN2` and `""`, for
  `"a"`/`"a "` (equal), `"a"`/`" a"` (different), `"a"`/`"a\t"` (different),
  and `"a  "`/`"a "` (equal). `NameKey` agrees with `SameName`, which is the
  existing property test's invariant.
- **gosmo live:** extend `TestLiveCaseTables`, or add a sibling test, so the
  server's `=` on `N'x'`/`N'x '` is checked against `SameName` for each
  collation class.
- **gossms:** the `pending_edits_test.go` refusal for `fg1`/`fg1 `. Then in
  the tmux harness, on a throwaway database: Database Properties ▸
  Filegroups ▸ Add `PRIMARY ` should be refused at Add with "already
  listed", not at Apply.

---

## Recommended implementation order

1. **B3 — edge-constraint cascades.** It is a safety-check bypass with a
   live repro, the feature's promise ("fails closed") is broken, and the fix
   follows W1's shape: a gosmo method plus a reason in `tableReasons`. Build
   and test gosmo first, then gossms. Run the live verification on win10cli
   and SQL2017.
2. **B2 — trailing spaces in `NameKey`.** A one-line core fix in gosmo with
   wide reach: 47 gossms call sites inherit it, and nothing else changes in
   gossms. Do it before B1 because it touches gosmo's collation file, which
   B1 does not, and the CHANGELOG entry batches with B3's.
3. **B1 — CLR UDT panic, option (A).** gosmo helper plus the two call
   sites. It is last because the live repro needs the user's OK for a
   trusted assembly on win10cli. The offline tests can land first. Then
   file the upstream go-mssqldb issue or PR (B). That is an outward-facing
   action, so ask before opening it.

After each item: `gofmt -w . && go vet ./... && staticcheck ./... &&
deadcode -test ./...` in each repo touched, `go test ./...` there, and
drive the built binary as `docs/testing.md` requires. Nothing is committed.
The user commits.
