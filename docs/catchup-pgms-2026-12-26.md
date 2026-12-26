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
- **C21 Compare Showplan starts one folder too high**: done 2026-12-26, uncommitted. The start path is now
  `filepath.Split`'s folder, which keeps the separator.
- **C22 The server's warnings on a write are lost**: done 2026-12-26, uncommitted (gosmo and gossms). gosmo's new
  `WithMessages` delivers a write's informational messages; Apply and the New dialogs add the first two to the success
  line. Which numbers count is a list (`serverWarnings`), as severity 10 also carries plain chatter.
- **C23 A table-level REVOKE takes column grants with it**: done 2026-12-26, uncommitted. GRANT and DENY do too, on
  2016 and 2025 alike (`docs/db-rules.md` § Permission gating). Securables and an object's Permissions page name the
  columns before Apply; `security grant/deny/revoke` is refused, exit 7, until `--confirm` repeats `--on`.
- **C24 DROP And CREATE loses a module's signatures and startup flag**: done 2026-12-26, uncommitted (gosmo; a test fake
  in gossms). A module's script now ends with `sp_procoption` for a startup procedure and a comment giving the
  `ADD SIGNATURE` for each signer. On 2016 and 2025 ALTER keeps the startup flag but loses every signature, so its script
  carries the comment too.

## Checks worth copying

- **C25 gosmo guards**: done 2026-12-26, uncommitted (gosmo, tests only). `TestNoQueryInsideARowScan`,
  `TestSweepCoversEveryRead` and `TestEveryWriteHasAScriptChange` work from one call graph of the source
  (`callgraph_test.go`). None found a bug in gosmo. The sweep was missing about 150 reads, now called on every instance.
  Writes that must read first (audits, step reorder, `AlterColumn` and others, listed in `scriptReads`) still read under
  `WithScript`; the test holds them to reads.

## Clean-up (no behaviour change)

- **C26 Take pgms's simplifications**: done 2026-12-26, uncommitted. `spec.Option.Spelling` is the one option spelling,
  `textutil.Thousands` replaces `thousands`, and the mapping loops use `slicex.Map`. Help, guide, schema and version
  output are unchanged but for the build's version.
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

1. C27.

## Checks

- A failing test first for C20 to C24. Drive C20, C21 and C22 in the built binary.
- C22 to C24 run live on win10cli's 2016 and 2025 instances. The author allowed throwaway databases, logins and
  objects there (2026-12-26): create them for the test, touch nothing existing, drop them all afterwards.
- Then the full suites of tuikit, gosmo and gossms, plus pgms for C20; `go vet`, `staticcheck`, `deadcode`.
