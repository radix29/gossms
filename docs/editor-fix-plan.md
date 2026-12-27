# Editor: fix plan

Four hunts, the last of 2026-12-25, over gossms and tuikit: the query editor, Find/Replace, completion,
statement selection, and opening and saving files. All four are fixed
(`git log -- docs/editor-fix-plan.md`).

**Evidence.** *Binary*: seen in the built gossms. *Probed*: reproduced by a throwaway test on the
real widget; reproduce it in the binary before fixing. *Read*: seen in the code only.

Paths: `editor/` is `~/go/tuikit/controls/editor/`, `dialogs/` is `~/go/tuikit/dialogs/`,
`tui/` is `internal/tui/`.

## Open

None left. What the fourth hunt changed beyond its fixes: F5 still runs a file that is not valid UTF-8,
with a note in Messages, and "Reopen as Windows-1252" (File menu) reads and saves an ANSI file.

## Checked, no change proposed

- About 60 statement shapes through Ctrl+Enter's splitter (MERGE, cursors, GRANT, CTEs, ALTER, BACKUP),
  and WHILE, TRY and labels this time. An IF or WHILE split from its body is by design (`StatementAt`'s comment).
- A 20,000-line script in one batch: a key and its redraw take about 0.5 ms, 14 ms beside a parenthesis;
  Ctrl+Enter takes 52 ms.
- Saving through a symbolic link keeps the link and the file's mode.
- AltGr on Windows: tcell already strips Ctrl+Alt from typed characters.
- Drawing a 1M-character JSON line takes about 25 ms a frame. Usable; the decision on per-token runs stands.
- Alt+Shift+Down onto a shorter line narrows the column selection. Fixing it needs a virtual caret past the line's end.
- A regular expression cannot match across lines. The search is per line by design (`searchMatch`).

## Checks

- A failing regression test before each fix, in the repo that owns the code.
- A key or help change also updates `tui/help_dialog.go`.
- Per repo: `gofmt`, `go vet`, `staticcheck`, and in gossms `deadcode -test`; the full tests once at the end.
- Then drive the built binary (`docs/testing.md`).
