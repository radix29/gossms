# Editor: fix plan

Third hunt of 2026-12-25, over gossms and tuikit: the query editor, Find/Replace, the clipboard
and statement selection. The first two hunts are fixed (`git log -- docs/editor-fix-plan.md`).
Delete an item when it lands, and this file with the last one.

**Evidence.** *Binary*: seen in the built gossms. *Probed*: reproduced by a throwaway test on the
real widget; reproduce it in the binary before fixing. *Read*: seen in the code only.

Paths: `editor/` is `~/go/tuikit/controls/editor/`, `dialogs/` is `~/go/tuikit/dialogs/`,
`tui/` is `internal/tui/`.

## B. Improvements

None left.

## Checked, no change proposed

- About 60 statement shapes through Ctrl+Enter's splitter (MERGE, cursors, GRANT, CTEs, ALTER, BACKUP): only an IF body's trailing `ELSE` found, now fixed.
- AltGr on Windows: tcell already strips Ctrl+Alt from typed characters.
- Drawing a 1M-character JSON line takes about 25 ms a frame. Usable; the decision on per-token runs stands.
- Alt+Shift+Down onto a shorter line narrows the column selection. Fixing it needs a virtual caret past the line's end.

## Checks

- A failing regression test before each fix, in the repo that owns the code.
- Per repo: `gofmt`, `go vet`, `staticcheck`, and in gossms `deadcode -test`; the full tests once at the end.
- Then drive the built binary (`docs/testing.md`).
