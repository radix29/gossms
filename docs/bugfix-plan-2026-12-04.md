# Bug-fix plan: review of gossms, gosmo and tuikit (2026-12-04)

Three bugs, each reproduced against the current trees (gossms `a2c5eb8` on
`review/bugfixes`, gosmo and tuikit at their working-tree HEADs). B1 and B2
were reproduced live on `win10cli` (17.0.1155.3) in throwaway databases, which
were dropped afterwards. B3 was reproduced by rendering the real
`ActivityMonitor` offscreen. B1 and B2 are in neither
`docs/open-threads.md`, `~/go/gosmo/OPEN-THREADS.md` nor `docs/decisions.md`.
B3 **confirms** the open thread "Fabric DW Activity Monitor: reported pin-time
mismatch" (`docs/open-threads.md` line 42), which says the mismatch could not
be reproduced. It is reproducible on every column but a bucket's first.

Back-compatibility breaks in gosmo and tuikit are allowed. B1 adds fields to
two gosmo structs and changes no existing behavior. B2 and B3 need no API
change.

| ID | Repo | Severity | Summary |
|----|------|----------|---------|
| B1 | gosmo + gossms | the script silently changes the object | A statistic's `AUTO_DROP = ON` and `PERSIST_SAMPLE_PERCENT = ON` are never read or scripted. The replayed statistic then blocks `ALTER TABLE … ALTER COLUMN` (Msg 5074/4922) and loses its persisted sample |
| B2 | gosmo | the script silently changes stored data | Columns created under `ANSI_PADDING OFF` are scripted under an unconditional `SET ANSI_PADDING ON`. The replayed table keeps trailing blanks and zeros the original trims. `Table.AlterColumn` flips such a column the same way |
| B3 | gossms | wrong time shown | A Fabric DW pin's time-axis callout shows the clicked column's instant, while its readout shows the bucket's start: `10:54` against `02 Dec 10:50`. On 24 h history every column disagrees |

## Recommended implementation order

1. **B2 (gosmo: `ScriptTable` + `AlterColumn`)**: the most severe, because a
   replayed script changes what the table stores, with no error. It is
   gosmo-only, has no API change and no version gate, and fixes Script Table
   in the TUI, the CLI and Generate Scripts at once.
2. **B1 (gosmo first, then gossms)**: the most work. It adds struct fields,
   two version gates (one of them build-based on two majors) and refusals,
   then gossms's statistic Properties and New Statistics dialog. It goes after
   B2 because both touch gosmo's scripter tests and live fixtures, so doing
   them one after the other avoids conflicts.
3. **B3 (gossms only)**: independent of the other two, small, and closes an
   open thread. It can land at any point. It is last only because it
   misreports a time, not data or schema.

Each step is its own commit, made by the user. Read `docs/testing.md` before
calling any step done. B1 and B2 each need a live run and a run of the built
binary (Script as CREATE in the TUI and `gossms script` on the CLI), not only
green tests.

---

## B1: statistic `AUTO_DROP` and `PERSIST_SAMPLE_PERCENT` are lost

### Symptom (live, 17.0.1155.3)

```sql
CREATE STATISTICS s_auto ON dbo.t (b) WITH AUTO_DROP = ON;
CREATE STATISTICS s_pers ON dbo.t (a) WITH SAMPLE 50 PERCENT, PERSIST_SAMPLE_PERCENT = ON;
```

`Scripter.ScriptStatistic` returns, for both:

```sql
IF NOT EXISTS (SELECT 1 FROM sys.stats WHERE name = N's_auto' AND object_id = OBJECT_ID(N'[dbo].[t]'))
CREATE STATISTICS [s_auto] ON [dbo].[t] ([b]);
```

After the scripts are replayed, the statistics read `auto_drop = 0` and
`persisted_sample_percent = 0`. With the original `s_auto`,
`ALTER TABLE dbo.t ALTER COLUMN b bigint` succeeds, because AUTO_DROP drops
the statistic instead of blocking. With the replayed one it fails:

```
The statistics 's_auto' is dependent on column 'b'. (5074)
ALTER TABLE ALTER COLUMN b failed because one or more objects access this column. (4922)
```

The persisted sample is lost as well, so later automatic updates go back to the
default sample. The same loss happens in every table and view script
(`ScriptOptions.Statistics`, on by default), Generate Scripts and
`gossms script`.

### Cause

- `~/go/gosmo/statistics.go:24` (`Statistic`) has no field for either
  option. `statisticSelect` (line 50) and its Fabric DW variant (line 61)
  read neither column.
- `CreateStatisticRequest` (line 263) and `buildCreateStatisticStatement`
  (line 299) cannot emit `AUTO_DROP` or `PERSIST_SAMPLE_PERCENT`.
- `~/go/gosmo/scripter_objects.go`: `buildStatisticScript` (line 241) passes
  only the filter, `NoRecompute` and `Incremental`. Its doc comment calls
  those "the three things that make it the statistic it is". The table/view
  path's `userStatisticsSelect` (line 275) and `scanUserStatistics`
  (line 288) read the same three.

### Version facts (checked live today)

| Instance | Build | `sys.stats.auto_drop` | `dm_db_stats_properties.persisted_sample_percent` | `sys.stats.has_persisted_sample` |
|---|---|---|---|---|
| `win10cli\SQL2016` | 13.0.6500.1 (SP3) | no | **yes** | no |
| `win10cli\SQL2017` | 14.0.2150.2 (RTM GDR) | no | **no** | no |
| `win10cli` | 17.0.1155.3 | yes | yes | yes |

- `auto_drop` arrived with 2022. Gate it with `bitSince(major, SQLServer2022, "s.auto_drop")`.
- `persisted_sample_percent` was **backported**: 2016 SP1 CU4 (13.0.4446)
  and 2017 CU1 (14.0.3006); 14.0.2150 (RTM + GDR) lacks it. A major-only gate
  is wrong both ways. `buildAtLeast(info, SQLServer2016, 4446)` alone is also
  wrong, because it is true for every 14 build, 14.0.2150 included, and the
  read would fail there. A gate is needed that requires major 13 ≥ 4446,
  major 14 ≥ 3006, and 15 or later. Put it beside `buildAtLeast` in
  `version_gate.go`, as one helper taking a build per major, and give it a
  `backported` entry in `version_gate_inventory_test.go`.
- `has_persisted_sample` is not needed: `persisted_sample_percent > 0` says
  the same thing.
- A fractional persisted percent cannot be scripted. `SAMPLE 1234 ROWS,
  PERSIST_SAMPLE_PERCENT = ON` persists `24.68` (verified), and
  `SAMPLE 12.5 PERCENT` is Msg 102 (verified).

### Fix

gosmo:

1. `Statistic`: add `AutoDrop bool` and `PersistedSamplePercent float64`,
   where 0 means none persisted.
2. `statisticSelect`: add `s.auto_drop` (bit gate) and
   `sp.persisted_sample_percent` (the new build gate; otherwise
   `CAST(NULL AS float)`). It is already `OUTER APPLY`ed, so a login that
   cannot read the DMF gets NULL, which is read as 0. The Fabric DW variant
   selects constants. `scanStatistic` scans both.
3. `userStatisticsSelect` + `scanUserStatistics`: the same two columns. This
   needs an `OUTER APPLY sys.dm_db_stats_properties(s.object_id, s.stats_id)`.
   Check that the batched all-tables form (`sc.tables` prefetch) stays one
   round trip.
4. `CreateStatisticRequest`: add `AutoDrop bool` and
   `PersistSamplePercent bool`. `buildCreateStatisticStatement` emits
   `AUTO_DROP = ON` and `PERSIST_SAMPLE_PERCENT = ON`. It refuses
   `PersistSamplePercent` without `FullScan` or `SamplePercent`
   (`ErrInvalidRequest`). `Table.CreateStatistic` refuses either option on
   an instance without it (`ErrUnsupportedVersion`, through the gates above,
   never a bare major comparison: `TestVersionGatesGoThroughMajorAtLeast`).
5. `buildStatisticScript` / `scriptTableStatistic`: carry `AutoDrop`. For a
   persisted sample:
   - 100 becomes `FULLSCAN, PERSIST_SAMPLE_PERCENT = ON`;
   - a whole number n becomes `SAMPLE n PERCENT, PERSIST_SAMPLE_PERCENT = ON`;
   - **a fractional value is the user's call**. Recommended: round *up* to the
     next whole percent and add a comment line naming the original
     (`-- persisted sample was 24.68 percent (SAMPLE n ROWS); rounded up`),
     the same pattern the hidden-filter comment uses. Never emit a decimal.
6. Rewrite the doc comment on `buildStatisticScript` (and
   `ScriptOptions.Statistics` in `scripter.go:68`), which now lists five
   options.
   **Found while implementing (2026-12-04):** SQL Server keeps
   `PERSIST_SAMPLE_PERCENT` only for a statistic built over rows. On an empty
   table, `CREATE STATISTICS … PERSIST_SAMPLE_PERCENT = ON` leaves
   `has_persisted_sample = 0`, and so does an `UPDATE STATISTICS` with it
   (13.0.6500 and 17.0.1155). A table or view script always creates its
   statistics on the empty table it just created, so the clause cannot take
   effect there. `scriptTableStatistic` keeps the clause and adds a comment
   giving the `UPDATE STATISTICS … WITH SAMPLE n PERCENT,
   PERSIST_SAMPLE_PERCENT = ON` to run once the data is loaded. A standalone
   Script Statistic replays against the populated table, and there it works.

gossms:

7. `internal/tui/statistics_props.go:86`: add Static rows "Auto drop" and
   "Persisted sample %" (each label must fit `propsheet.LabelWidth`:
   `TestNoPropertySheetLabelIsTruncated`).
8. `internal/tui/new_statistics_dialog.go:122` and `:180`: add checks "Drop
   automatically on schema change" (AUTO_DROP) and "Persist sample percent",
   greyed with a reason when the server lacks them (the `gate`/ServerInfo
   `AtLeast`/`AtLeastBuild` pattern; `docs/ui-rules.md` on disabled
   controls). Enable "Persist" only when Sampling is Full scan or Sample
   percent. Update the dialog's Note.
9. README, only if it describes the statistics dialog's options.

### Tests

- gosmo offline: `buildCreateStatisticStatement` (each option, the
  Persist-without-sample refusal); `buildStatisticScript` with AutoDrop,
  whole and fractional persisted percents, and 100; the gate helper per
  (major, build) on 13.0.4445/4446, 14.0.2150/3006 and 15; the inventory
  entry (`TestEveryVersionGateIsInTheInventory`).
- gosmo live (`-tags livedb`): a round-trip test in the style of today's
  repro. Create both statistics, script them, drop them, replay, and compare
  `auto_drop` and `persisted_sample_percent`. Then the ALTER COLUMN that the
  replay must not block. Run it on 17, run `TestLiveGatedColumnsMatchTheCatalog`
  and `TestLiveVersionSweep` on **13 and 14** (14.0.2150 is the instance the
  new gate exists for), and run the statistics reads there.
- gossms: the props page and dialog tests, then the built binary in the tmux
  harness: New Statistics with both options on 17 (and greyed on 2017), then
  Script Statistic as CREATE.

---

## B2: per-column `ANSI_PADDING OFF` is scripted as ON, and `AlterColumn` flips it

### Symptom (live, 17.0.1155.3)

```sql
SET ANSI_PADDING OFF;
CREATE TABLE dbo.t (id int NOT NULL, v varchar(10) NULL, b varbinary(10) NULL);
SET ANSI_PADDING ON;
ALTER TABLE dbo.t ADD w varchar(10) NULL;
```

`Scripter.ScriptTable` emits `SET ANSI_PADDING ON;` and one CREATE TABLE
with all four columns. Replayed:

| table | `v` padded | `b` padded | `w` padded | `INSERT … ('a   ', 0x0100)` → `DATALENGTH(v)`, `DATALENGTH(b)` |
|---|---|---|---|---|
| original | 0 | 0 | 1 | 1, 1 |
| replayed | 1 | 1 | 1 | **4, 2** |

So a recreated legacy table (anything built on SQL 2000-era settings) stores
trailing blanks and trailing zero bytes that the original drops, with no error.

The same loss is in `Table.AlterColumn`. `ALTER COLUMN v varchar(20) NULL` on
an unpadded column, under the driver's default `ANSI_PADDING ON`, leaves
`is_ansi_padded = 1` (verified live). That breaks the method's own contract
("reads the column from sys.columns first and restates what it has"), which
already covers collation, SPARSE and the mask.

### Cause

- `~/go/gosmo/scripter_table.go:411`: `if opts.AnsiPadding { "SET ANSI_PADDING ON" }`
  runs whatever the columns were created under. `ScriptOptions.AnsiPadding`
  (`scripter.go:50`) is a plain on/off switch.
- `~/go/gosmo/table_columns.go`: `Column` (line 13) has no padding field.
  `columnSelectWith` (line 156) does not read `c.is_ansi_padded`, and neither
  does `columnAttributes` (line 415), which `AlterColumn` (line 322) reads
  first.

### Which columns it applies to

`sys.columns.is_ansi_padded` is meaningful only for `char`, `varchar`,
`binary`, `varbinary` (not `MAX`) and, per the docs, "variant". It reads 0
for every other type, so the bare bit must not be trusted. A column is
**unpadded** when `is_ansi_padded = 0` and its type is one of those four, not
`MAX`. Check `sql_variant` live before including it. `nchar`/`nvarchar`/MAX
types are always padded.

### Fix (gosmo)

1. `Column`: add `IsANSIPadded bool`, read from `c.is_ansi_padded` in
   `columnSelectWith`. `scanColumns` (line 270) scans it, and so does the
   prefetch batch (`scripter_table_prefetch.go:108` goes through
   `columnSelectWith`). Add an unexported `unpadded()` predicate applying the
   rule above.
2. `buildTableScript` (`scripter_table.go:382`, the SET at line 411):
   - if no column is unpadded, emit as today;
   - if every applicable column is unpadded (the common legacy case), emit
     `SET ANSI_PADDING OFF;` before the CREATE TABLE and `SET ANSI_PADDING ON;`
     after its batch, so the rest of the script and the session go back to ON;
   - **mixed**: SSMS's shape. CREATE TABLE holds the columns up to the first
     change of setting, then each later run is `SET ANSI_PADDING <x>;
     ALTER TABLE … ADD <run>;`, ending ON. This keeps `column_id` order. The
     CREATE then cannot hold a PRIMARY KEY/UNIQUE/CHECK that names a column
     added later, so those move to the `ALTER TABLE … ADD CONSTRAINT`
     statements after the runs. Where the table kind cannot take that (a
     `PERIOD FOR SYSTEM_TIME` or a computed column over a later column, a
     ledger or graph table), recommended: keep one CREATE under ON and write a
     comment naming the unpadded columns, the same pattern as
     `previewFeaturesNote`. **This fallback rule is the user's call.**
   - `ScriptOptions.AnsiPadding = false` keeps its current meaning: no SET
     lines, so mixed tables are scripted as one CREATE. Document that in the
     option's comment.
   - Never emit OFF on Fabric DW, or where the catalog never reports 0.
3. **Not implementable as written (found 2026-12-04):** `ALTER COLUMN` makes
   the column padded even under `SET ANSI_PADDING OFF`, in the same batch or
   a separate one, on 13.0.6500, 14.0.2150 and 17.0.1155 alike. Documented on
   `AlterColumn` and in gosmo's `OPEN-THREADS.md` instead. Original step:
   `AlterColumn` (line 322): read `is_ansi_padded` in `columnAttributes`.
   When the column is unpadded and the *new* type is one ANSI_PADDING
   applies to, emit `SET ANSI_PADDING OFF; ALTER TABLE …; SET ANSI_PADDING ON;`.
   Use the same text on both paths: through `execIn` (an `sp_executesql`
   batch, where SET ends with the call anyway) and inside `InTransaction`
   (the statement runs directly on the transaction's session, where a SET
   persists, so the trailing ON is required). The masked path's
   `execAtomic` must get the SET in the same batch. Check that `execAtomic`
   sends one batch. Add the padding bullet to the doc comment's restated
   attributes.

### Tests

- Offline: `buildTableScript` with all-unpadded, mixed (including a PK on a
  later column) and padded-only tables; `ScriptOptions.AnsiPadding = false`;
  `AlterColumn`'s statement text for an unpadded column, inside and outside a
  transaction (the fake driver records statements).
- Live: today's repro as a test (`live_script_fidelity_test.go` or
  `live_script_roundtrip_fidelity_test.go` are the natural homes). Script,
  rename the original aside, replay, compare `is_ansi_padded` per column and
  the two `DATALENGTH`s. Then `AlterColumn` on an unpadded column keeps
  `is_ansi_padded = 0`. Run on 13 and 17.
- Binary: Script Table as CREATE and `gossms script` on such a table. Run the
  output in a query window and check `sys.columns`.

---

## B3: Fabric DW pin: axis callout and readout give different times

### Symptom (offscreen render of the real panel, 1 h history = 12 five-minute buckets on a 112-column plot)

```
       -60min      -45min      -30min      -15min        10:54    11:00 │
 Data Read (MB)                                   │ 02 Dec 10:50     │  │
```

The pin is on bucket 10:50–10:55 (identity and readout `02 Dec 10:50`, value
correct), but the time-axis callout says **10:54**. On the right-most column
the callout says `11:00` while the readout says `02 Dec 10:55`. On 24 h
history (288 buckets on 112 columns) **all 112 columns** disagree, by up to
~13 minutes (`00:15` against `02 Dec 00:08`). The two agree only when the
clicked column's instant rounds to its bucket's start minute. That explains
why the open thread's screenshot (`02:23` in both) looked fine and the report
looked intermittent.

### Cause

- `internal/tui/activity_monitor_tooltip.go:36`: `PinTime` is the clicked
  column's own instant (`end − (Right−1−Col) × column interval`), and
  `PinIndex` (`internal/tui/fabricdw/pin.go:60`) needs exactly that to
  relocate the column.
- `internal/tui/fabricdw/pin.go:125`: `DrawPin` also uses it as the callout's
  text (`p.Time = f.PinTime…Format("15:04")`).
- `internal/tui/fabricdw/pin.go:101`: `PinDetails` captions the readout with
  the pinned source bucket's start (`s.Times[i]`).

On an expanded plot a bucket spans several columns, and on a compressed one a
column stands for the peak bucket of several (`fabricDisplayBuckets`). Either
way the column's instant is not the bucket's start.

### Fix (gossms only)

1. Keep `PinTime` as the clicked instant (relocation still needs it).
2. In `DrawPin`, take the callout text from the pinned bucket, not from
   `PinTime`. Resolve the bucket as `PinDetails` does (the `s.Times` entry
   whose `BucketTime` equals `pin.Time`), or better, record the bucket's
   start in `State` when `PinDetails` resolves it, so the draw does no O(n)
   string scan per frame. Format it `15:04` in Local, as the caption does.
   Caption and callout then agree by construction.
3. Leave the callout where it is (under the clicked column): the readout and
   identity name the bucket, and the callout's job is to name the same
   moment. (Optional, tuikit: a `Pin.Callout` override beside `Pin.Caption`
   would replace `DrawPin`'s copy-and-overwrite of `Time`. It is not needed
   for the fix.)
4. Delete `docs/open-threads.md` § "Fabric DW Activity Monitor: reported
   pin-time mismatch" once fixed. Open items are closed by deletion.

### Tests

- New test in `internal/tui/activity_monitor_sources_test.go`: a 12-bucket/1 h
  and a 288-bucket/24 h snapshot at width 120. Pin **every** plot column,
  render, and assert that the time row's callout text equals the caption's
  `HH:mm`. Read the rendered row, not `PinTime`. Add a DST fall-back case,
  since `TestFabricLocalDisplayKeepsUTCSourceAndDistinctFallBackPins` shows
  repeated local clocks are in scope.
- The existing relocation tests must stay green:
  `TestFabricPinSurvivesResizeButRejectsUndrawnData`,
  `TestFabricLeftEdgePinSurvivesShrinkingWhenItsSourceRemains`,
  `TestFabricExpandedDailyPinsKeepOriginalDatesValuesAndDetails`.
- No Fabric warehouse is reachable here, so the binary cannot be driven
  against one. That stays under the existing "Fabric DW Activity Monitor:
  live verification" open thread.
