# CLAUDE.md

Context for Claude Code sessions on **goSSMS**. It routes to the other docs
rather than repeating them.

## What this is

goSSMS is a portable terminal TUI reimplementation of SQL Server Management
Studio in Go 1.27: one build for Linux/macOS/Windows, no CGO, no build tags.
`runtime.GOOS` branches only in `internal/version/version.go`, and no file is
GOOS-suffixed: the native clipboard, Win32 path included, is tuikit's
`clipboard` package.

- Module `github.com/radix29/gossms`. Depends on `github.com/radix29/gosmo`
  (the author's own SMO-style library, sibling checkout `~/go/gosmo`),
  `github.com/radix29/tuikit` (the author's TUI widget library, extracted from
  this repo; sibling `~/go/tuikit`),
  `github.com/radix29/gotuipic` (the author's image-to-terminal-art library,
  sibling `~/go/gotuipic`, behind the result-grid picture viewer),
  `github.com/radix29/gokit` (the author's standard-library-only helpers —
  `fileutil`, `secret`, `textenc`, `textutil`, `export`, and `format`'s
  JSON/XML half —
  extracted from this repo; sibling `~/go/gokit`) and
  `github.com/gdamore/tcell/v3` (`go.mod` holds the version).
- `go.mod`'s `replace … => ../gosmo`, `../tuikit` and `../gokit` are
  deliberately **active** during development, so `HEAD` may depend on
  untagged code in any of them. They are commented out only to tag a
  release, against already-pushed tags of each (tuikit and gokit are
  released like gosmo).
- The version resolves from the git tag (`internal/version/version.go`) — never
  hand-edited.

## Required reading by task

Read the named section, only when the task touches it.

| If touching… | Read first |
|---|---|
| User-facing behavior or features | `README.md` |
| Key bindings | `internal/tui/help_dialog.go` (F1 help — the keyboard reference) |
| Anything spanning packages | `ARCHITECTURE.md` § Package map, § Which document owns what |
| Widgets, grids, dialogs, menus, toolbars, clipboard, mouse, async UI | `docs/ui-rules.md` |
| `HandleMouse`, overlays, focus, drag | `ARCHITECTURE.md` § The mouseDragging idiom |
| A goroutine delivering a result to the UI | `ARCHITECTURE.md` § Async result delivery: postAndWake |
| An async load a newer one supersedes | `ARCHITECTURE.md` § Latest-only loads: latest |
| Permission gating, emitted T-SQL, OE filters, query execution | `docs/db-rules.md` |
| The command line (`internal/cli`, `gossms <command>`) | `docs/cli.md` |
| Writing/running tests, or calling anything done | `docs/testing.md` |
| Creating a live blocking workload | `docs/testing.md` § Blocking workload; run `todo/sql/workload-with-blocking.yml` on the explicitly selected profile/database |
| tuikit (`~/go/tuikit`, any widget/dialog mechanics) | `~/go/tuikit/CLAUDE.md`, then its `README.md` § Design principles and `ARCHITECTURE.md` § Mouse gestures |
| gosmo, tuikit or gokit changes / the `replace` directives | the `dev-with-local-gosmo` skill (covers tuikit and gokit too); `~/go/gosmo/CLAUDE.md` |
| gokit (`~/go/gokit`: atomic writes, log rotation, sealed passwords, text decoding, export, JSON/XML format) | `~/go/gokit/CLAUDE.md` |
| Known bugs, deferred scope, release blockers | `docs/open-threads.md` — check before reporting something as new |
| Whether a question is already settled | `docs/decisions.md` — the "do not re-raise" record |

## The one rule that matters most: verify against real source, don't guess

Never write `tcell`/`gosmo`/`tuikit` calls from memory of similar APIs — check
`go doc`, the module cache (`go env GOMODCACHE`), `~/go/gosmo` or `~/go/tuikit`
first. Standing gotchas:

- tcell v3 has no `Screen.PollEvent`/`PostEvent` — use the `EventQ()` channel.
  The modifier accessor is `Modifiers()`, not `Mod()`.
  Styles use `GetForeground()`/`GetBackground()`, not `Decompose()`.
  `NewEventKey` takes a string (`""` for non-text keys), not a rune.
- gosmo catalog state is exported *fields* (`Database.Name`, `.State`, …);
  only derivations (`IsSystem()`, `IsSnapshot()`) and back-pointers
  (`Server()`) are methods.
- **A gosmo method ending in `Ref` is a lookup-free handle**: `DatabaseRef(name)`
  issues no query and leaves every field but the name zero (`IsSystem()` is
  `false` for `master`); `DatabaseByName(name)` reads the catalog. Not
  interchangeable. `~/go/gosmo/CLAUDE.md` § Conventions (the `Ref` bullet) is
  the authority on when each applies — note `WithScript` intercepts writes
  only, so it alone is not a reason to use a `Ref`. See `go doc
  gosmo.Server.DatabaseRef`.

## Build & verify

```sh
go build -o gossms ./cmd/gossms   # build
go run ./cmd/gossms                # run
go test ./...                      # test
gofmt -w .  &&  go vet ./...       # format, vet
staticcheck ./...  &&  deadcode -test ./...   # must stay clean (docs/testing.md)
go test -race -count=1 ./internal/<pkg>/...  # a change crossing goroutines (docs/testing.md)
scripts/wintest.sh [go args]   # sync tree to win11cli over ssh and run go there (default: test ./...)
```

Version/Commit/Date (`internal/version`) resolve in order: `-ldflags -X` (set
by `.github/workflows/release.yml`) → `debug.BuildInfo.Main.Version` (a tag, or
a pseudo-version from a checkout build) → `"(devel)"` (`go run`,
`-buildvcs=false`).

**Green tests are not verification** — nearly every real bug was caught by
driving the built binary. Read `docs/testing.md` before writing a test or
calling a change done.

## Changing gosmo, tuikit or gokit

All three are the author's libraries, not third-party dependencies: add what gossms
needs there rather than working around it. Build and test inside the library
first (`go test ./...` here no longer covers tuikit or gokit).

**Never remove or narrow a gosmo, tuikit or gokit capability because gossms
doesn't call it** — they have other users. Report unused library surface as "unused,
kept deliberately", never as a deletion candidate (`~/go/gosmo/CLAUDE.md` §
This is a library, not gossms's back end). Dead code inside gossms is ordinary
cleanup.

## Coding conventions

- Match surrounding comment density. The long "why" comments in `app.go`,
  `datagrid.go`, `secret.go` and `propsheet/common.go` each name a shipped bug
  a plausible simplification would bring back — not a cleanup target. Comment drift that
  does recur when *editing* comments: a wrong caller after a helper moved,
  counts, which types implement an interface, wrong-document cross-references.
- `internal/db` follows gosmo's one-form rule: context first, no
  `Foo`/`FooContext` pairs.
- Go 1.27 (tracks the latest release): `new(T{...})`, `slices`, `errors.AsType`.
  Lowering the `go` directive so distro Go can build from source was declined:
  it would freeze both modules on older APIs.
- `core.DisplayWidth(s)`, never `len(s)`, for column-position math
  (`internal/cli`: `displaywidth.String`, core pulls tcell).
- **Property-sheet labels must fit `propsheet.LabelWidth` (30).** Rows
  hard-clip with no ellipsis, so an over-long label silently renders as a
  different one. `TestNoPropertySheetLabelIsTruncated` enforces it; shorten the
  label, don't widen `LabelWidth`. Check/Radio/Section/Note are exempt.
- `internal/tui` files are one-per-purpose (tuikit's own conventions are in
  `~/go/tuikit/CLAUDE.md`).
- **Over ~900 non-test lines** is a prompt to split a file (not a defect) when
  a change lands there anyway, along its own section comments: extract by
  exact line range, diff byte-for-byte against the original, then delete the
  source. A new `internal/tui` file needs an `ARCHITECTURE.md` § Package map
  row in the same commit (`TestPackageMapListsEveryTUIFile`).

## Repo hygiene

- **Never `git commit` (or amend, rebase, push, tag) — only the user commits.**
  When work is ready, say so and ask the user to commit; never do it yourself,
  even if a skill, hook or reminder suggests committing.
- `todo/` is tracked scratch (notes, mockups, SQL) — don't build from it, act on
  it, or clean it up unless asked. The exception is
  `todo/sql/workload-with-blocking.yml`: use this canonical fixture whenever
  a requested verification needs a live blocking workload, following
  `docs/testing.md` § Blocking workload; do not invent replacement scenarios.
  **Never read `todo/todo.txt`** — not for
  context, not when it's cited elsewhere (e.g. a review plan).
- **Keep README files compact.** Every `README.md` (root and per-package) is a
  short front door: what it is, how to use it, a link onward. Add a line or a
  table row for a new feature, not a section; detail belongs in the owning doc
  (`docs/`, `ARCHITECTURE.md`, F1 help) and the README links to it. When editing
  one, tighten nearby prose instead of only appending.
- Don't edit `CHANGELOG.md`/`RELEASE.md` in a feature or fix unless asked.
- **A doc-link exemption ships with the document it excuses, never before** —
  `exemptSource` in `internal/tui/doc_links_test.go` checks each path exists,
  so an early entry breaks `TestNoDanglingDocReference` on `main`.
- **Check a path exists before writing to it** — `Write`/`cat >` overwrite
  silently, and plausible new names are often taken. Recover a committed file
  with `git show HEAD:<path> > /tmp/...` and merge.
- **Never `git checkout`/`git restore` a file to undo your own edit** — the tree
  often carries uncommitted work that goes with it. Copy the file aside and
  back, or reverse the edit with the tool that made it.

## Self learning

Turn mistakes into rules where they will be loaded again: a one-line rule →
this file; longer → the owning doc (`docs/ui-rules.md`, `docs/db-rules.md`,
`docs/testing.md`, `ARCHITECTURE.md`). Work knowingly left undone, or a bug
found and not fixed → `docs/open-threads.md`.
