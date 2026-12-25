# Editor: fix plan

Third hunt of 2026-12-25, over gossms and tuikit: the query editor, Find/Replace, the clipboard
and statement selection. The first two hunts are fixed (`git log -- docs/editor-fix-plan.md`).
Delete an item when it lands, and this file with the last one.

**Evidence.** *Binary*: seen in the built gossms. *Probed*: reproduced by a throwaway test on the
real widget; reproduce it in the binary before fixing. *Read*: seen in the code only.

Paths: `editor/` is `~/go/tuikit/controls/editor/`, `dialogs/` is `~/go/tuikit/dialogs/`,
`tui/` is `internal/tui/`.

## A. Bugs

### A5. Running a column selection breaks an earlier column copy (tuikit, probed)

- Copy column A, select column B, press F5, paste: A goes in as plain lines, not as a column.
- Cause: `SelectedText` (`editor/editor_selection.go`) records the column mark on every read, and running reads it.
- Fix: a read-only sibling that leaves `blockClip` alone, for `scriptToRun`, `ExecuteSelection` and
  `FindReplaceDialog.show`. `SelectedText` stays the clipboard's.

### A6. "In selection only" hides matches from F3 (tuikit, probed)

- Replace with that option on, close the dialog, type on the selection's first or last line, press F3:
  "No matches", with every match still highlighted. The edit emptied the scope (`syncScope`).
- Fix: `FindNext` searches the whole document once the scope is lost. Replace and Replace All must still
  refuse: they never touch text the user did not select.

### A7. Most invisible characters are not marked (tuikit, probed)

- Only U+200B, U+FEFF and U+00A0 show a dot. Still invisible: control characters (U+0000-U+001F but tab, U+007F-U+009F),
  U+00AD, U+2060, and the direction marks U+200E/F, U+202A-E, U+2066-9, which copies from Windows dialogs often carry.
- Fix: extend `isInvisible` and `isZeroWidthInvisible` (`editor/editor_tabs.go`); all of these measure 0 columns and
  never join a cluster. Also mark U+202F, which has a column. Leave U+200C and U+200D: scripts and emoji need them.
- Update the F1 line "Marked dot".

### A8. Tab over several lines puts spaces on blank lines (tuikit, probed)

- `a`, blank, `b` becomes `    a`, four spaces, `    b`. Ctrl+/ already skips blank lines.
- Fix: `IndentLines` (`editor/editor_actions.go`) skips empty lines when the range has a line with text.

### A9. Opening Replace overwrites "Find what" with the scope (tuikit, probed)

- With "In selection only" ticked, a selection inside one line replaces the search term already typed.
- Fix: `show` does not seed the field in Replace mode while that box is ticked.

## B. Improvements

Each is a behaviour change, so pick the ones you want. Recommended: B1, B2, B3.

- **B1.** Show the caret's line and column, as SSMS does; nothing in the panel shows them now (read).
- **B2.** PgUp/PgDn scroll by a page. Today the first PgDn from the top scrolls one line, as only the caret moves (probed).
- **B3.** Ctrl+C and Ctrl+X with nothing selected take the whole line, as in SSMS; now they do nothing (read).
- **B4.** `\n` and `\t` in a regex replacement. The editor can already insert line breaks; the dialog cannot ask for one (probed).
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

1. A6, A9: Find/Replace, together.
2. A5, A7, A8: small and independent.
3. The B items you pick, one change each.

## Checks

- A failing regression test before each fix, in the repo that owns the code.
- A7 changes widths: add the new characters to `monkeyRunes` in `editor/editor_monkey_test.go`.
- Per repo: `gofmt`, `go vet`, `staticcheck`, and in gossms `deadcode -test`; the full tests once at the end.
- Then drive the built binary (`docs/testing.md`), with word wrap on and off for A7 and B2.
- A key change (B2, B3) also updates `tui/help_dialog.go`.
