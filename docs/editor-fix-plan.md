# Editor and input fields: fix plan

Second hunt of 2026-12-25, over gossms and tuikit: the query editor, Find/Replace, saving,
and `widgets.InputField`. The first hunt's seven bugs are fixed (`git log -- docs/editor-fix-plan.md`).
Delete an item when it lands, and this file with the last one.

**Evidence.** *Probed*: reproduced by a throwaway test on the real widget. *Read*: seen in the
code only. Nothing here has been seen in the built binary yet: reproduce there before fixing.

Paths: `editor/` is `~/go/tuikit/controls/editor/`, `widgets/` is `~/go/tuikit/widgets/`,
`tui/` is `internal/tui/`.

## B. Improvements

Each is a behaviour change, so pick the ones you want.

Query editor (read):

- **B8.** Go to Line (Ctrl+G). `Editor.GoToLine` exists and only the Messages pane uses it.

## Checked, no change proposed

- AltGr on Windows: tcell already strips Ctrl+Alt from typed characters.
- Drawing a 1M-character JSON line takes about 25 ms a frame. Usable; the decision on per-token runs stands.
- Alt+Shift+Down onto a shorter line narrows the column selection. Fixing it needs a virtual caret past the line's end.

## Order

The B items you pick, one change each.

## Checks

- A failing regression test before each fix, in the repo that owns the code.
- Per repo: `gofmt`, `go vet`, `staticcheck`, and in gossms `deadcode -test`; the full tests once at the end.
- Then drive the built binary (`docs/testing.md`).
- A key change (B8) also updates `tui/help_dialog.go`.
