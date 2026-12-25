# Editor and input fields: fix plan

Second hunt of 2026-12-25, over gossms and tuikit: the query editor, Find/Replace, saving,
and `widgets.InputField`. The first hunt's seven bugs are fixed (`git log -- docs/editor-fix-plan.md`).
Delete an item when it lands, and this file with the last one.

**Evidence.** *Probed*: reproduced by a throwaway test on the real widget. *Read*: seen in the
code only. Nothing here has been seen in the built binary yet: reproduce there before fixing.

Paths: `editor/` is `~/go/tuikit/controls/editor/`, `widgets/` is `~/go/tuikit/widgets/`,
`tui/` is `internal/tui/`.

## A. Bugs

### A3. Undo loses history after 500 characters (tuikit, probed)

- Every keystroke is its own step and `maxUndoSteps` is 500: type 700 characters, undo everything, and
  200 remain. On a 1M-character line the 64 MB cap leaves only about 15 characters undoable.
- Fix in `editor/editor_undo.go`: merge a typed character into the newest step when it continues it: same row,
  caret where that step left it, same kind of edit, no selection or block. Break the run at a word start,
  Enter, paste, a caret move, or a save. Do the same for runs of Backspace and Delete.
- The merged step keeps the first step's `old` lines, so later characters cost no line copy.
- Risk: the highest here. Extend `TestEditorUndoRestoresEveryEditPath` and the monkey test first;
  `applyStep` stays unguarded (`docs/decisions.md`).

### A4. A found match can be scrolled out of view (tuikit, probed)

- With the view scrolled right, Find Next to a match further left scrolls only until the caret, at the match's
  *end*, is the first visible column. "needle" at columns 7-13 ended with `scrollCol` 13: fully hidden.
- `SelectRange` (Ctrl+Enter, triple-click) does the same to a statement that ends on a short line.
- Fix: a reveal helper in `editor/editor_search.go` that shows start and end when both fit, else the start
  for a match; use it in `selectMatch` and `SelectRange`. Leave the view alone if the range is already visible.
- `keepView` must still win for mouse selections.

### A5. Replace All freezes on a long line (tuikit, probed)

- Each match rebuilds its whole line, so cost is quadratic: 5,000 / 10,000 / 20,000 matches on one JSON
  line took 0.4 / 1.6 / 5.2 s, literal or regexp, with the UI blocked. Many short lines are fine.
- Fix `ReplaceAll` in `editor/editor_search.go`: build each row once from its pieces, then one `setLine` or `replaceRange`.
  `replacementFor` also scans `line.locs` from the start per match: walk both lists together.
- Keep: one undo step, scope tracking (`scopeAfterReplace`), tab expansion, line breaks in the replacement.
- Test: result equal to the old algorithm on random input, plus a benchmark at 20,000 matches.

### A6. Indenting whole lines drops the first indent from the selection (tuikit, probed)

- Select lines 1-2 from column 0, press Tab, then Ctrl+X: four spaces stay behind, and a paste puts
  line 1 back unindented. The anchor is moved past the spaces just inserted.
- `ToggleLineComments` already fixed this for its prefix. Fix `IndentLines` (`editor/editor_actions.go`) alike:
  a selection end at column 0 stays at 0; a caret with no selection still moves with its character.

### A7. A column copied in one query tab pastes as plain lines in another (tuikit, probed)

- `blockClip` is per `Editor`, so the rectangle is recognised only in the editor it came from.
- Fix: share the mark between editors (package state on the UI goroutine, like `defaultIndentWidth`).
  Text equality still decides, so a newer copy from elsewhere pastes normally.

### A9. Invisible characters are kept (tuikit, probed)

- `InputField.Paste` drops control characters because they "rode along invisibly", but keeps U+FEFF and
  U+200B: a server name copied from a web page fails to connect with nothing to see.
- Fix: drop those two in `InputField.Paste`. Keep U+200D, which emoji need.
- In the editor do not alter pasted text. Showing such characters is B7.

### A10. Ctrl+Shift+Z undoes instead of redoing (tuikit, probed)

- `NormalizeKey` folds it to Ctrl+Z, and the binding ignores Shift. Only terminals that report the chord are affected.
- Fix: Shift on `KeyCtrlZ` redoes. Add it to the F1 help beside Ctrl+Y.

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

- `editor/editor.go:43`: block selection "stays rune-indexed"; it is display columns now (`blockXBounds`).
- `editor/document.go:73`: "a paste is one mutation per rune"; it is one splice.
- `editor/editor_input.go:390` and tuikit's `ARCHITECTURE.md`: Paste no longer calls `insertNewline` per line.
- `editor/editor_draw.go:118`: "the caller excludes the current match"; it does not (`matchSpansForLine`).

## Checked, no change proposed

- AltGr on Windows: tcell already strips Ctrl+Alt from typed characters.
- Drawing a 1M-character JSON line takes about 25 ms a frame. Usable; the decision on per-token runs stands.
- Alt+Shift+Down onto a shorter line narrows the column selection. Fixing it needs a virtual caret past the line's end.

## Order

1. A4, A6, A7, A9, A10: small and independent, in tuikit.
2. A5, then A3 on its own, since it changes how every edit is recorded.
3. The B items you pick, one change each. C goes along with the file it is in.

## Checks

- A failing regression test before each fix, in the repo that owns the code.
- Per repo: `gofmt`, `go vet`, `staticcheck`, and in gossms `deadcode -test`; the full tests once at the end.
- Then drive the built binary (`docs/testing.md`), with word wrap on and off for A3, A4 and B3.
- Key changes (A10, B3, B4, B8) also update `tui/help_dialog.go`.
