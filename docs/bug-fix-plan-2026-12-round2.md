# Bug-fix plan, 2026-12-15 (round 2)

Second review of gossms, gosmo, tuikit and gokit, after the round-1 fixes
(config type errors, gokit textenc round trip, tuikit TabGroupLayout floors)
landed. Three new bugs, each reproduced live against `win10cli` (read-only
queries; the one tempdb procedure created for Bug 3 was dropped). Nothing in
the repos was edited.

Status: **plan only, not implemented.** Do not commit; the user commits.

## Bug 1 - Script As EXECUTE fails when a parameter is named @return_value (gosmo)

`~/go/gosmo/scripter_dml.go` `buildExecuteScript` (line ~206) always declares
`@return_value int` for the procedure's return code, and declares each OUTPUT
parameter under its own name. A procedure with an OUTPUT parameter named
`@return_value` (any case, on a case-insensitive collation) gets the variable
declared twice.

Repro (live, tempdb):

```sql
CREATE PROCEDURE dbo.zz_probe_rv @return_value int OUTPUT AS SET @return_value = 7; RETURN 0;
```

`gossms script object -p win2025 -d tempdb dbo.zz_probe_rv --as execute` emits

```sql
DECLARE @return_value int;
DECLARE @return_value int;
EXEC @return_value = [dbo].[zz_probe_rv]
     @return_value = @return_value OUTPUT;
```

which fails with Msg 134 ("The variable name '@return_value' has already been
declared"). The TUI's Script Procedure as > EXECUTE To shares the builder. Even
without the duplicate DECLARE, the return code and the OUTPUT value would land
in one variable.

Fix:
1. In `buildExecuteScript`, pick the return-code variable name first:
   `@return_value`, else `@return_value_2`, `_3`, … until no parameter name
   matches it case-insensitively (`strings.EqualFold`, the safe side for any
   collation: a variable name compares under the database collation).
2. Use that name in the DECLARE, `EXEC @x = …` and the final
   `SELECT 'Return Value' = @x`.
3. Tests in `scripter_dml_test.go`: a parameter `@return_value` (OUTPUT and
   input), and `@RETURN_VALUE`; assert each declared variable is unique and
   the return code goes to the renamed variable. Extend
   `live_execproc_script_test.go` with such a procedure and run the generated
   script (it must parse and return both values).

No API change; gossms needs nothing beyond the `replace`d gosmo.

**Fixed 2026-12-15 (uncommitted, gosmo):** `returnValueVariable` in
`scripter_dml.go`; `TestBuildExecuteScriptReturnValueAvoidsParameterNames`,
`TestLiveScriptExecuteReturnValueParameter`. Repro re-run with the binary: it
emits `@return_value_2`, and the script returns 7 and 0 on win10cli.

## Bug 2 - `--param` accepts datetime/smalldatetime values the server refuses (gossms CLI)

`internal/cli/cmd/param.go` `dateLiteral` (line ~362) validates every date
type against one regexp whose fraction is `[0-9]{1,7}`, and its usage hint
advertises `YYYY-MM-DD[Thh:mm[:ss[.fffffff]]]` for `datetime` and
`smalldatetime` too. The server converts the N'…' literal to `datetime` or
`smalldatetime` only with at most 3 fractional digits (verified live: `.12`
works for both; `.1234` and `.1234567` fail with Msg 241 for datetime and
Msg 295 for smalldatetime).

Repro:

```sh
gossms query run -p win2025 -Q 'SELECT @t AS t' --param 't=2026-01-01T10:00:00.1234567:datetime'
```

gives `SQL_ERROR` 8114 ("Error converting data type nvarchar to datetime")
after connecting, where `docs/cli.md` § --param promises a value with a
bad form is a `USAGE_ERROR` refused before connecting, and the hint told the
user the 7-digit form was valid.

Fix:
1. In `dateLiteral`, for `datetime` and `smalldatetime` refuse a fraction of
   more than 3 digits (`USAGE_ERROR`, "has N fractional digits; datetime
   takes at most 3"). Trailing zeros don't count, as in `decimalFits`:
   `.1230000` is accepted and sent as `.123`.
2. Make `form` per type: `YYYY-MM-DD[Thh:mm[:ss[.fff]]]` for `datetime` and
   `smalldatetime`, `.fffffff` for `datetime2` and `datetimeoffset`.
3. Leave rounding within the type's precision alone: `docs/cli.md` already
   records that "the time types still round to their own precision".
4. Tests: `param_test.go` table rows for `datetime`/`smalldatetime` with 3, 4
   and 7 digits (and `.1230000`); `live_query_param_test.go`: for every date
   type, the longest form the validator accepts must convert on the server
   (the gap this bug fell through).
5. Docs: the `--param` bullet in `docs/cli.md` (~line 895) names the 3-digit
   limit for `datetime`/`smalldatetime`.

**Fixed 2026-12-15 (uncommitted, gossms):** `dateLiteral` in `param.go`;
`TestParseParamDate` rows, `TestParseParamDateHintForm`,
`TestLiveParamDateLongestForm`; `docs/cli.md` § --param. Repro re-run with the
binary on win10cli: `.1234567:datetime` is `USAGE_ERROR` before connecting
(exit 2), `.1230000:datetime` runs as `.123`, `datetime2` keeps 7 digits.

## Bug 3 - A three-part object name is compared to the database case-sensitively (gossms CLI)

`internal/cli/cmd/objectname.go` `objectName` (line ~96) checks a
`db.schema.name` argument with `parts[0] != database`, where `database` is the
catalog's spelling (`Database.Name`). Database names compare under the server
collation, case-insensitive by default.

Repro (live):

```sh
gossms object describe healthclinic.dbo.x -p win2025 -d healthclinic
```

```
MESSAGE: object name "healthclinic.dbo.x" names database [healthclinic]; this command looks in [HealthClinic]
HINT: Pass -d [healthclinic] and name the object as schema.name.
```

The hint asks for exactly what was passed. Same for `data`, `maint index`
and `security` permission targets (the four `parseObjectName` callers:
`data.go:182`, `maint_index.go:265`, `security_permissions.go:556`, `:575`).

Fix:
1. Give `parseObjectName` the server collation (a new parameter; the callers
   have the `*gosmo.Server` and `common.go` already has `serverCollation`)
   and compare with `gosmo.SameName(collation, parts[0], database)`.
2. Keep the refusal for a real mismatch; its message is fine then.
3. Tests in `objectname_test.go`: `HealthClinic` vs `healthclinic` passes with
   `""` and a `_CI_` collation, fails with a `_CS_`/`_BIN2` one; a bracketed
   `[healthclinic].dbo.x` the same.
4. Grep `internal/cli` for other `!=`/`==` comparisons of a user-typed
   database, login or AG name against a catalog name (`serverCollation`'s
   doc lists the name kinds); fix any found the same way.

**Fixed 2026-12-15 (uncommitted, gossms):** `parseObjectName(s, database,
collation)` compares with `gosmo.SameName`; all six call sites (the plan
missed `object.go:446` and `security_permissions.go:607`) pass
`serverCollation`. `TestParseObjectNameDatabaseCollation`; `docs/cli.md` §
Object names. The grep found no other user-typed name compared exactly (the
remaining `==` compare catalog spellings; `lastBackupRows` already folds).
Repro re-run with the binary on win10cli (`SQL_Latin1_General_CP1_CI_AS`):
`object describe`, `data count`, `security grant --dry-run` and `maint
index-rebuild --dry-run` accept `healthclinic.dbo.Appointments` and
`[HEALTHCLINIC]…`; `otherdb.dbo.Appointments` is still `USAGE_ERROR` (exit 2).

## Recommended implementation order

1. **Bug 1 (gosmo EXECUTE script).** A generated script that does not parse,
   in a library with other users; smallest change, self-contained in one
   builder. Land it in gosmo with its tests, then `go test ./...` in gossms
   against the active `replace`.
2. **Bug 2 (`--param` datetime).** Breaks the CLI's documented contract
   (USAGE_ERROR before connecting); local to `param.go` plus a doc line.
3. **Bug 3 (three-part name case).** A false refusal with a misleading hint;
   needs a signature change across four callers, so do it last.

Per bug: change, `gofmt -w .`, `go vet ./...`, `staticcheck ./...`,
`deadcode -test ./...`, `go test ./...`, then drive the built binary per
`docs/testing.md` with the repro commands above (Bug 1: also run the emitted
script on the server; create the throwaway procedure in tempdb and drop it).
Update `CHANGELOG.md` only when asked.

## Reviewed and not a bug

Re-checked the round-1 fixes (config `decodeConfig`/`Connection.UnmarshalJSON`
type errors, gokit `textenc` UTF-32LE/UTF-16LE disambiguation and UTF-8
U+FEFF, tuikit `TabGroupLayout.Split`): correct. `go test -race` is clean in
gossms `internal/...`, tuikit and gokit. Probed without findings: query-result
sorting (decimal sort keys against `big.Rat`, float/int/datetimeoffset keys,
async sort supersession), tuikit host-sorted `DataGrid` views
(`SetView`/`SetSortedView`/`ApplySort`/`SetPendingSort`), `TabGroup` pages and
`GridTabs`, grapheme/column helpers (property-tested against displaywidth),
`InputField` editing and numeric kinds, `Splitter`, chart scales and axis
labels; xevent filter text round trip (`AndTerms` -> `ParseFilter`,
property-tested); CLI argument and response-file parsing, text/markdown
output; gosmo restore planning (`PlanRestore`, `Moves`), Agent schedules,
bulk value converters, browser dialer cache, DML templates other than
EXECUTE. Narrow edge cases left alone: tuikit `GraphemeAt` splits a CR LF pair
(unreachable: every line entry point folds line endings first); a showplan
`MissingIndexGroup` with more than one `MissingIndex` would merge their
columns (SQL Server emits one).
