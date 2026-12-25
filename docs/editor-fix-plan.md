# Editor: fix plan

Third hunt of 2026-12-25, over gossms and tuikit: the query editor, Find/Replace, the clipboard
and statement selection. The first two hunts are fixed (`git log -- docs/editor-fix-plan.md`).
Delete an item when it lands, and this file with the last one.

**Evidence.** *Binary*: seen in the built gossms. *Probed*: reproduced by a throwaway test on the
real widget; reproduce it in the binary before fixing. *Read*: seen in the code only.

Paths: `editor/` is `~/go/tuikit/controls/editor/`, `dialogs/` is `~/go/tuikit/dialogs/`,
`tui/` is `internal/tui/`.

## B. Improvements

Each is a behaviour change, so pick the ones you want.

- **B5.** Ctrl+Enter on an IF's body selects `SELECT 2 ELSE`, which fails to parse: leave out the trailing `ELSE` (probed).
  Format Document shares the splitter, so trim in `StatementAt`, not in `StatementCutter`.
- **B6.** Undo restores the selection a deletion or overtype replaced (probed).
- **B7.** Seeding Find from a selection with Regular expression ticked escapes it: `count(*)` is now an invalid regex (probed).
- **B8.** Grey out Edit > Cut and Paste on read-only text, and Undo/Redo with no history (read).

## Checked, no change proposed

- About 60 statement shapes through Ctrl+Enter's splitter (MERGE, cursors, GRANT, CTEs, ALTER, BACKUP): only B5 found.
- AltGr on Windows: tcell already strips Ctrl+Alt from typed characters.
- Drawing a 1M-character JSON line takes about 25 ms a frame. Usable; the decision on per-token runs stands.
- Alt+Shift+Down onto a shorter line narrows the column selection. Fixing it needs a virtual caret past the line's end.

## Order

The B items you pick, one change each.

## Checks

- A failing regression test before each fix, in the repo that owns the code.
- Per repo: `gofmt`, `go vet`, `staticcheck`, and in gossms `deadcode -test`; the full tests once at the end.
- Then drive the built binary (`docs/testing.md`).
