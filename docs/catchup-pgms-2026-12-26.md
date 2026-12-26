# Catch up gossms and gosmo with pgms and pgmo (2026-12-26)

Compared: pgms `6b84981..03da7f9` (29 commits) and pgmo `732ebcc..0f3a31c` (30), against gossms
`9f3f133` and gosmo `76f425c`; plus every file both programs share. Nothing is fixed yet. IDs
continue from the 2026-12-25 plan (C8 to C19, closed). Delete this file when the last item lands.
The other direction is the plan of the same date in pgms's `docs/`.

**Evidence.** *test* = shown by a throwaway test; *code* = read, not driven: reproduce it first;
*ask the server* = depends on SQL Server behaviour not checked yet.

## Bugs

- **C20 A name typed in a list and never added is dropped by OK**: done 2026-12-26, uncommitted. tuikit's `ListEditor`
  refuses it through the new `propsheet.NotAdded`, also used by every gossms page with an Add field of its own; the
  other fields an Add button reads use `refuseUnadded`. Extended Properties no longer writes a new property's value
  over the selected one. pgms can drop its wrapper (W104).
- **C21 Compare Showplan starts one folder too high** (code; pgms `plan_compare_open.go:90`)
  - `filepath.Dir` has no trailing separator, so `FileDialog` opens the parent and puts the folder's name in the File field.
  - Fix at `plan_compare_open.go:86`: add the separator.
- **C22 The server's warnings on a write are lost** (code; pgmo `d4e3acd`, pgms `c3c5383`)
  - gosmo writes through plain `ExecContext`, which returns no informational message. Case to reproduce: New Index on
    a key wider than 1,700 bytes succeeds with only a warning that later inserts can fail.
  - gosmo: a `WithMessages(ctx, fn)` like pgmo's `WithNotices`, read through `sqlexp` as `backup.go` does.
  - gossms: Apply and the New dialogs add the first two to the success line with `noteApply`. Choose which
    numbers count: severity 10 also carries plain chatter (`sp_rename`, `sp_configure`).
- **C23 A table-level REVOKE may take column grants with it** (ask the server; pgms `6ee83da`)
  - Try GRANT, DENY and REVOKE on a table holding a column grant and a column DENY of the same permission, 2016 and 2025.
  - If any goes: Securables and `security grant/deny/revoke` name the columns and ask first. If none does, record it in `docs/decisions.md`.
- **C24 DROP And CREATE loses a module's signatures and startup flag** (code; pgmo `0e8ddac`)
  - The module scripter restores trigger order and disabled state, but mentions neither `ADD SIGNATURE` nor `sp_procoption`.
  - Startup: restate it. Signatures: a comment naming each signer, since signing again needs the private key.
    Check whether ALTER loses them too.

## Checks worth copying

- **C25 gosmo guards** (pgmo `rows_test.go`, `versionsweep_reflect_test.go`)
  - `TestNoQueryInsideARowScan`: the rule is in gosmo's `CLAUDE.md` with no test behind it.
  - `TestSweepCoversEveryRead`: `sweepMustCall` is a hand-kept list, so a new read can miss the version sweep.
  - `TestEveryWriteHasAScriptChange`: every exported write must capture under `WithScript` and send nothing.

## Clean-up (no behaviour change)

- **C26 Take pgms's simplifications** (pgms `298b378`, `03da7f9`)
  - One option spelling: `cli/agent/guide.go:290` and the same switch in `cli/help.go` become `spec.Option.Spelling`.
  - `thousands` in `cli/output/text.go` becomes gokit's `textutil.Thousands`.
  - Mapping loops left in `cli/args`, `cli/tree.go`, `cli/help.go` and `cli/output/json.go` become `slicex.Map`.
- **C27 Completion sort** (pgms `03da7f9`): `completion_candidates.go:551` lowers both labels and ranks both
  items in every comparison. Benchmark on 50,000 names first; sort prepared keys only if it shows.

## Already here

- Negative numbers, columns named `count`, cut-short plans, typed values on the grid, rights after Apply (C8 to C12).
- `CREATE SCHEMA … GRANT` is `admin`; `SELECT * INTO` expands correctly (both tested).
- Editor, clipboard, Go to Line, file change and Windows-1252 work: pgms took it from here.

## Not applicable or declined

- PostgreSQL only: partitions, client encoding, JIT, `search_path`, COPY, pg_cron, `ctid`, PUBLIC, overloads.
- Declined by the author on 2026-12-25: backup history list, Locks tab. pgms added no other feature in this range.

## Order

1. C21.
2. C23 on the test server: its answer may close it.
3. C22, then C24: gosmo first, then gossms.
4. C25, C26, C27.

## Checks

- A failing test first for C20 to C24. Drive C20, C21 and C22 in the built binary.
- C22 to C24 run live on win10cli's 2016 and 2025 instances. The author allowed throwaway databases, logins and
  objects there (2026-12-26): create them for the test, touch nothing existing, drop them all afterwards.
- Then the full suites of tuikit, gosmo and gossms, plus pgms for C20; `go vet`, `staticcheck`, `deadcode`.
