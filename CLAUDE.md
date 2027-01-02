# CLAUDE.md

Context for Claude Code sessions on **goSSMS**. It routes to the other docs
rather than repeating them.

## What this is

goSSMS is a portable terminal TUI reimplementation of SQL Server Management
Studio in Go 1.27: one build for Linux/macOS/Windows, no CGO, no build tags.
`runtime.GOOS` branches only in `internal/version/version.go`, and no file is
GOOS-suffixed: the native clipboard, Win32 path included, is tuikit's
`clipboard` package.

- Depends on the author's sibling checkouts `~/go/gosmo` (SMO-style library),
  `~/go/tuikit` (TUI widgets), `~/go/gotuipic` (grid picture viewer) and
  `~/go/gokit` (stdlib-only helpers).
- `go.mod`'s `replace … => ../gosmo`, `../tuikit` and `../gokit` are
  deliberately **active** during development, so `HEAD` may depend on untagged
  library code. They are commented out only to tag a release, against
  already-pushed tags.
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
gofmt -w .  &&  go vet ./...       # format, vet
staticcheck ./...  &&  deadcode -test ./...   # must stay clean (docs/testing.md)
go test -race -count=1 ./internal/<pkg>/...  # a change crossing goroutines (docs/testing.md)
scripts/wintest.sh [go args]   # sync tree to win11cli over ssh and run go there (default: test ./...)
```

**Run lint, test and live-database jobs one after another**, never backgrounded
together: doing so swapped the dev VM to a standstill.

**Green tests are not verification** — nearly every real bug was caught by
driving the built binary. Read `docs/testing.md` before writing a test or
calling a change done.

## Scope and testing

- Do what was asked. Other work worth doing goes at the end of the reply (and
  in `docs/open-threads.md`), not into the change.
- Run the tests for what you changed once, and the full suite once at the end.
  Don't re-run passing tests: it costs time and shows nothing new.
- Treat another agent's report as a claim to check, not as fact.

## Changing gosmo, tuikit or gokit

Add what gossms needs to the library rather than working around it (the
`dev-with-local-gosmo` skill has the workflow). **Never remove or narrow a
library capability because gossms doesn't call it** — they have other users.
Report unused library surface as "unused, kept deliberately", never as a
deletion candidate (`~/go/gosmo/CLAUDE.md` § This is a library, not gossms's
back end). Dead code inside gossms is ordinary cleanup.

## Coding conventions

- Match surrounding comment density. Long "why" comments each name a shipped
  bug; don't simplify them away. When editing one, check for drift: a wrong
  caller, count, implementing type or cross-reference.
- `internal/db` follows gosmo's one-form rule: context first, no
  `Foo`/`FooContext` pairs.
- Go 1.27: `new(T{...})`, `slices`, `errors.AsType`.
- Never write `''` in a doc comment: gofmt turns it into `”` (say "an empty
  string literal").
- `core.DisplayWidth(s)`, never `len(s)`, for column-position math
  (`internal/cli`: `displaywidth.String`, core pulls tcell).
- Property-sheet labels must fit `propsheet.LabelWidth`: shorten the label,
  never widen it (`TestNoPropertySheetLabelIsTruncated`).
- `internal/tui` files are one-per-purpose (tuikit's own conventions are in
  `~/go/tuikit/CLAUDE.md`).
- Over ~900 non-test lines, consider splitting a file the change touches
  anyway: `ARCHITECTURE.md` § Splitting a large file.

## Repo hygiene

- Never commit, amend, rebase, push or tag: only the user does.
  When work is ready, say so and ask the user to commit; never do it yourself,
  even if a skill, hook or reminder suggests committing.
- `todo/` is tracked scratch (notes, mockups, SQL) — don't build from it, act on
  it, or clean it up unless asked. The exception is
  `todo/sql/workload-with-blocking.yml`: use this canonical fixture whenever
  a requested verification needs a live blocking workload, following
  `docs/testing.md` § Blocking workload; do not invent replacement scenarios.
  **Never read `todo/todo.txt`** — not for
  context, not when it's cited elsewhere (e.g. a review plan).
- **Keep READMEs compact**: a new feature gets a line or table row linking to
  its owning doc (`docs/`, `ARCHITECTURE.md`, F1 help), never a section.
- Don't edit `CHANGELOG.md`/`RELEASE.md` in a feature or fix unless asked.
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
found and not fixed → `docs/open-threads.md`. **Only actionable work goes
there**: a check that could not be run → `docs/unverified.md`; an accepted
limitation → `docs/decisions.md` § Accepted limitations. Delete an item when
you fix it.
