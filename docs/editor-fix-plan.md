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

Input fields (`widgets/input_field.go`), all probed as missing:

- **B1.** Double-click selects the word, and a drag then extends by words; Shift+click extends the selection.
  The editor has both. A password field selects everything: a word would show where its spaces are.
- **B2.** Undo in a field. `docs/decisions.md` keeps Ctrl+Z for a property sheet's Revert, so this means
  changing that decision. Recommendation: leave it.

Query editor (B3-B6 probed, B7-B8 read):

- **B3.** Home goes to the first non-blank character, then to column 0 on a second press, as in SSMS.
- **B4.** Tab moves to the next indent stop and Shift+Tab back to the previous one. Today Tab always adds four
  spaces, so column 2 goes to 6, and a line indented by 6 dedents to 2.
- **B5.** Ctrl+/ ignores blank lines. Today `-- a`, blank, `-- b` becomes `-- -- a`, `-- `, `-- -- b` instead of being
  uncommented. The code comment calls this intended, so it needs your yes.
- **B6.** Alt+Z keeps an ordinary selection; only a column selection has to go.
- **B7.** Mark invisible characters (U+200B, U+FEFF, U+00A0) in the text, as they give baffling syntax errors.
- **B8.** Go to Line (Ctrl+G). `Editor.GoToLine` exists and only the Messages pane uses it.

## C. Comments that no longer match the code

Fix in passing, in the files touched above:

- `editor/document.go:73`: "a paste is one mutation per rune"; it is one splice.
- `editor/editor_draw.go:118`: "the caller excludes the current match"; it does not (`matchSpansForLine`).

## Checked, no change proposed

- AltGr on Windows: tcell already strips Ctrl+Alt from typed characters.
- Drawing a 1M-character JSON line takes about 25 ms a frame. Usable; the decision on per-token runs stands.
- Alt+Shift+Down onto a shorter line narrows the column selection. Fixing it needs a virtual caret past the line's end.

## Order

The B items you pick, one change each. C goes along with the file it is in.

## Checks

- A failing regression test before each fix, in the repo that owns the code.
- Per repo: `gofmt`, `go vet`, `staticcheck`, and in gossms `deadcode -test`; the full tests once at the end.
- Then drive the built binary (`docs/testing.md`), with word wrap on and off for B3.
- Key changes (B3, B4, B8) also update `tui/help_dialog.go`.
