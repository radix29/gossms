# Review plan — gossms, gosmo and tuikit (2026-12-03, second pass)

Bug hunt across gossms `b12fb79`, gosmo `c437bb6` and tuikit `2168df4`. The
three findings are not in `docs/open-threads.md` or `docs/decisions.md`, and
none repeats the 2026-12-02 (W1–W5) or the first 2026-12-03 (B1–B3) review.
IDs are prefixed **C** to keep them apart from those.

Evidence: C1 and C3 are reproduced by throwaway unit probes (since deleted),
C2 live on win10cli (SQL Server 17, throwaway database `gossms_probe_trg` and
login `gossms_probe_lg`, both dropped). C1's end-to-end repro needs a
case-sensitive server collation, which no test instance has (see C1 › Verify).

## Findings

| ID | Repo | Kind | Severity | Summary |
|----|------|------|----------|---------|
| C1 | gossms | bug: the safety check fails open | medium | `--max-rows-affected` folds case when it collects `USE` targets (`safety.UseDatabases`) and resolves `UPDATE`/`DELETE` aliases (`aliasOf`). On a `_CS_`/`_BIN2` server, `USE sales` after `USE Sales` is never checked, and `DELETE t FROM dbo.Other T` checks `dbo.Other` instead of `dbo.t`. The triggers and cascades of the table actually written go unchecked |
| C2 | gossms (+ gosmo docs) | bug: filter results | low–medium | An Object Explorer filter's server pushdown and its client pass disagree on names with trailing spaces. `LOWER(name) <> LOWER(@p)` pads and `matchText` does not, so `[Orders ]` is hidden by **both** `Name equals Orders` and `Name does not equal Orders` |
| C3 | tuikit | bug: rendering | low | `InputField.adjustScroll` keeps the caret's **first** column in view, not the whole cluster. With the caret on a double-width character at the right edge, the character is blanked (the clip rule) and the caret is drawn over nothing. Delete then removes a character the user cannot see |

Also read and found sound: the `Use Database` menu item and `changeDatabase`,
`checkWriteTargets` (apart from C1), `tableReasons` (trigger visibility checked
live: a login with only `DELETE` on the table sees its triggers in
`sys.triggers`), `fileDeltas`/`waitDeltas`/`counterSet.value`, the JSON and
XML exporters, `textenc`, the showplan missing-index script, gosmo's
`ColumnTypes` panic recovery, `NameKey`'s trailing-space change and its
callers, `partitionBoundaryLiteral`, the Agent schedule text and
HHMMSS/YYYYMMDD codecs, `timeConv`/`moneyConv`/`numberText`,
`ParseServerAddress`, `ResolveServer`/`InstanceKey`, tuikit's `Poster`,
`Tasks`, `Stack.Sync`, `FileDialog` navigation, the path rules, `charts.Scale`
and `FormatValue`, and `DataGrid.SetSourceReordered`.

---

## C1 — `--max-rows-affected` folds case on `USE` targets and aliases

### Symptom

`checkWriteTargets` (`internal/cli/cmd/query_writes.go:33`) looks for a
target in the run's database and in every database a `USE` in the script
names. It dedups that list correctly with `gosmo.SameName` under the server
collation (line 51), but the list it receives is already folded:
`safety.UseDatabases` (`internal/cli/safety/writes.go:258`) keeps one name per
case-insensitive spelling (`containsFold`, line 278).

Probe: `UseDatabases("USE Sales;\nDELETE dbo.t;\nUSE sales;\nDELETE dbo.t;")`
returns `[Sales]`. On a case-sensitive server, `Sales` and `sales` are two
databases, and the second `DELETE` lands in `sales`. If `dbo.t` exists in
`Sales` (or the run's database) without a trigger or cascading key, the check
passes. The `sales` copy's `ON DELETE CASCADE` or `SET NOCOUNT ON` trigger
still runs, uncounted. That is the failure `docs/cli.md` § Transactions says
the check exists to catch. If no other database has `dbo.t`, the write is
refused ("no table by that name"), so the hole needs a same-named table in a
database whose name differs only in case.

`aliasOf` (`writes.go:190`) has the same flaw in the classifier.
`strings.EqualFold(aliasText(t), alias)` (line 205) matches the target `t` to
the alias `T` in `DELETE t FROM dbo.Other T`. Under a `_CS_` database
collation, `t` is not that alias: it is the table `dbo.t`, cross-joined with
`dbo.Other` (valid T-SQL, which deletes all of `dbo.t` when `Other` has rows).
`Write.Parts` becomes `dbo.Other`, so `Other`'s triggers and keys are checked
and `dbo.t`'s are not. The rows deleted from `t` are still counted, because
`t` is the statement's target, but its cascades and triggers are not.

`TestUseDatabases` (`writes_test.go:122`) pins the folding (`USE APP` folds
into `app`). `TestCLIComparesNamesUnderCollation` guards only
`internal/cli/cmd`, so `internal/cli/safety` was never checked against the
`docs/db-rules.md` rule.

### Fix

`internal/cli/safety` does not import gosmo and has no collation, so it stops
deciding case. It reports exact spellings and leaves the collation call to the
caller, or refuses when it cannot tell.

1. **`UseDatabases`**: dedup by exact spelling (`slices.Contains`), and delete
   `containsFold`. `checkWriteTargets` already folds under the server
   collation, so a case-insensitive server sees no change. Rewrite the doc
   comment: "each spelling once; the caller compares them under the server
   collation".
2. **`aliasOf`**, alias match (line 205): an exact match resolves as today.
   A match that only `EqualFold` finds returns `derived = true`, so the write
   is refused. Return a distinct reason, e.g. "an alias that matches only
   ignoring case, which the check cannot resolve without the database
   collation", by adding an `ambiguous` result or by setting `Unresolvable` in
   `readWrite`. That is fail-closed and needs no collation. On a
   case-insensitive database it refuses only scripts that spell an alias two
   ways, which is rare and fixed by matching the case.
3. **`aliasOf`**, two tables under one alias (line 234): compare `n.raw` with
   `name.raw` exactly. A case-only difference then reads as two names and
   refuses, which refuses more and is safe.
4. **`cteNamed`** (line 176) keeps `EqualFold`: a false match only refuses
   more. Say so in its comment.
5. **Guard**: generalize `TestCLIComparesNamesUnderCollation` to walk
   `internal/cli/safety` too, with its own allowlist (`cteNamed`: refuses
   more; the keyword checks in `token.is` and similar). Or move the walker
   into `internal/cli/clitest` and call it from both packages. Each allowlist
   entry keeps its reason.

### Tests

- `TestUseDatabases`: `USE app … USE APP` returns both spellings. A new
  `checkWriteTargets` unit test with a fake server collation: under `_CS_`,
  `Sales` and `sales` are both looked up; under `_CI_`, one lookup.
- `readWrite`: `DELETE t FROM dbo.Other T` gives `Unresolvable` with the
  ambiguity reason. `DELETE x FROM dbo.Other x` still resolves to
  `dbo.Other`. `DELETE X FROM dbo.Other x` is refused.
- `FuzzClassify` keeps passing. Add the C1 scripts to its corpus.

### Verify

There is no `_CS_` server here. Either install a case-sensitive instance
(the user's call), or verify the alias half on win10cli with a throwaway
database created `COLLATE Latin1_General_CS_AS`: it holds `dbo.t` (with an
`ON DELETE CASCADE` child) and `dbo.Other`. Run
`gossms query run … --allow write --max-rows-affected 1000 -Q "DELETE t FROM dbo.Other T"`:
it must be `BLOCKED` before the fix is merged and after. The `USE` half needs
a case-sensitive *server* collation, because database names compare under
it. Its unit test (fake collation) is the evidence until such an instance
exists. Record that gap in `docs/open-threads.md` § Verification gaps.

---

## C2 — Object Explorer filter: pushdown and client disagree on trailing spaces

### Symptom

`docs/db-rules.md` says the pushdown "either reproduces [the client's]
comparison exactly … or refuses". For Equals and Not Equals on a name with
trailing spaces, it does neither:

- the server half, gosmo `ObjectFilter.clause` (`object_filter.go`), uses
  `LOWER(col) = LOWER(@p)` and `<>`, which follow SQL's padding rule:
  `'Orders ' = 'Orders'`.
- the client half, `matchText` (`internal/tui/explorer_filter.go:249`), uses
  `strings.ToLower(got) == want`, with `want` trimmed and `got` not, so
  `"orders " != "orders"`.

Live (17, throwaway database): with `dbo.[Orders ]` and `dbo.Orders2`,
`WHERE LOWER(name) <> LOWER(N'Orders')` returns `t`, `audit` and `Orders2`,
without `[Orders ]`. `WHERE LOWER(name) = LOWER(N'Orders')` returns
`[Orders ]`. In gossms:

| Filter | Server returns `[Orders ]`? | Client keeps it? | Shown |
|---|---|---|---|
| Name equals `Orders` | yes | no | no |
| Name does not equal `Orders` | no | (yes) | **no** |

The table matches neither A nor not-A. Pushdown applies to tables, views,
procedures and functions (`serverFilter` callers in `explorer_objects.go`,
`detail_browser_tables.go` and `detail_browser_runs.go`). A folder that
cannot push down (a criterion pushdown refuses) shows it under Not Equals,
so the same filter's result depends on what else is in it.

gosmo itself changed `SameName`/`NameKey` today (`b188f0b`) to treat `FG1`
and `FG1 ` as one name under every collation. The client side should follow
the same rule.

### Fix

1. **gossms `matchText`**: for `opEquals`/`opNotEquals`, compare
   `strings.TrimRight(got, " ")`, U+0020 only (the server's padding rule, as
   `gosmo.NameKey`'s doc states). Leave Contains and Not Contains alone:
   `LIKE` keeps trailing spaces in the column value, so `'Orders ' LIKE '%s %'`
   holds and `strings.Contains` agrees. Both sides trim the typed value.
   Update the doc comment ("as SQL Server's `=` does, trailing spaces
   ignored").
2. **gosmo `ObjectFilter`**: no behaviour change. Document on `TextEquals`/
   `TextNotEquals` that `=`/`<>` ignore trailing spaces, so a caller
   reproducing the filter client-side knows the rule. Optionally export a
   `MatchText(op, got, want)` helper beside `ObjectFilter` that implements the
   exact client-side twin of `clause`, so the two halves live in one file and
   cannot drift. `matchText` then calls it. Recommended. It is new library
   surface, so the user decides.

### Tests

- `explorer_filter_test.go`: a table `"Orders "` is kept by Equals `Orders`
  and dropped by Not Equals `Orders`, Schema likewise.
- A property test over `TestNodeFilterPushdown`'s cases: for each criterion
  and a set of names including trailing-space ones, the client result is a
  subset of the server-side semantics. Use gosmo's SQL-semantics helper if
  step 2 adds one.
- gosmo `live_objectfilter_test.go`: add a `[name ]` table and assert the
  Equals/Not Equals rows.

### Verify

Live on win10cli: a throwaway database with `[Orders ]`, a Tables folder
filter Name not equal `Orders`, then Name equals `Orders`, driven in the
built binary (tmux harness). It is shown exactly once across the two.
Repeat with an extra non-pushable criterion so the folder reads unfiltered,
to check that both paths agree.

---

## C3 — tuikit `InputField`: caret on a clipped wide character

### Symptom

`adjustScroll` (`widgets/input_field.go:596`) scrolls until
`ColumnOfRune(cursor) < scroll + W`, that is, until the caret cluster's
*first* column is in view. A double-width cluster starting in the last
column does not fit, and `Draw` blanks it (correctly: tcell owns both
cells). That blank cell is the caret.

Probe (W = 10): `SetValue("abcdefghi漢x")`, Home, then Right ×9 leaves
`cursor=9 scroll=0` and draws `[abcdefghi ]`. The caret is on `漢`, which is
not shown. Delete removes the hidden `漢`, and typing inserts before it.
Reaching the same caret from the right (End, Left) scrolls far enough, so
the field shows different text for the same caret position depending on the
direction of approach.

`TestInputFieldClipsAWideRuneAtTheRightEdge` covers the clip with the caret
elsewhere (`cursor = 0`), never with the caret on the clipped cluster.

Every host of `InputField` inherits this: dialogs, propsheet text rows, the
file dialog, and gossms's filter box and server name.

### Fix

In `adjustScroll`, keep the caret's whole cluster in view: `cw` is the
cluster's width (`core.GraphemeAt(runes, cursor)`), or 1 at the end of the
value, where the caret is a one-cell block. Scroll right when
`col + cw > scroll + W`: `scroll = col + cw - W`. The left rule
(`col < scroll`) and the tail clamp are unchanged. The tail clamp
(`last = width(all) - W + 1`) stays valid, because a cluster ending at the
last column fits once `scroll = width(all) - W`. Check the password mask too:
`displayRunes` makes every cluster width 1, so nothing changes there.

Check the editor's horizontal scroll (`controls/editor`, `editor_hscroll_test.go`)
for the same rule while there. If it already accounts for the caret's
width, note that; if not, fix it the same way. The same check applies to any
other single-line control that scrolls by caret column (grep
`ColumnOfRune(` callers).

### Tests

- `widgets/input_field_width_test.go`: the probe above. After Right ×9 the
  last box cells show `漢`, and the caret cell is the cluster's start.
- A width-1 caret at the end still scrolls by one (existing
  `TestInputFieldScrollsInColumns` stays green).
- `input_field_monkey_test.go`: add an invariant that the caret's cluster is
  always fully inside `[scroll, scroll+W)` after every key.

### Verify

In the built gossms binary (tmux harness), type a CJK server name longer
than the Connect dialog's Server field, then press Home and walk Right
across the wide characters. Every character the caret lands on is visible.

---

## Recommended implementation order

1. **C1** first: it is the only fail-open in a safety check, and it is all
   gossms (`internal/cli/safety`, `internal/cli/cmd`). Start with the
   `UseDatabases` change and its tests, then the `aliasOf` refusal, then
   extend the `EqualFold` guard to the safety package so it stays fixed.
   Run `go test -race ./internal/cli/...`.
2. **C3** next, in tuikit: small, self-contained, no API change. Build and
   test inside `~/go/tuikit` first, then gossms against the active
   `replace`. Doing it before C2 means C2's live drive also runs on the
   fixed `InputField`.
3. **C2** last. The gossms `matchText` change is independent and can land
   alone. If the user chooses the optional gosmo `MatchText` helper, add it
   in gosmo (test there, live test included), then switch gossms to it in the
   same session.
4. After all three: `gofmt -w . && go vet ./... && staticcheck ./... &&
   deadcode -test ./...` in each touched repo, then the live drives listed
   under each Verify. Record the case-sensitive-server gap (C1) in
   `docs/open-threads.md`.
