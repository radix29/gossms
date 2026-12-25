# Editor: fix plan

Fourth hunt of 2026-12-25, over gossms and tuikit: the query editor, Find/Replace, completion,
statement selection, and opening and saving files. The first three hunts are fixed
(`git log -- docs/editor-fix-plan.md`). Delete an item when it lands, and this file with the last one.

**Evidence.** *Binary*: seen in the built gossms. *Probed*: reproduced by a throwaway test on the
real widget; reproduce it in the binary before fixing. *Read*: seen in the code only.

Paths: `editor/` is `~/go/tuikit/controls/editor/`, `dialogs/` is `~/go/tuikit/dialogs/`,
`tui/` is `internal/tui/`.

## A. Bugs

### A1. Saving a file that is not valid UTF-8 destroys its text without asking (gossms, binary)

- Open an ANSI script holding `N'café'` (byte E9), type a character, press Ctrl+S: the file now holds
  EF BF BD (`�`). There is no question, and the original byte is gone.
- The only warning is the status line at open. At 100 columns it is cut off at "undec…", before it
  says that saving replaces the bytes. The next message overwrites it.
- Cause: `openFileData` (`tui/app_panel_actions.go`) reports `lossy` and drops it; `saveQueryPanel`
  (`tui/app_query_actions.go`) never knows.
- Fix: keep the flag on `QueryPanel`. `saveQueryPanel` asks before writing over that file, No focused,
  as for "File Changed on Disk". Save As to another path needs no question. Clear the flag after a write.
- The close and quit prompts save through `saveQueryPanel` too: No must leave the panel open.
- F5 sends the `�` to the server, where `gossms query run` refuses such a script (read). See Decisions.

### A2. The caret disappears when the results pane opens (tuikit, binary)

- 60-line script, 100x40 terminal, caret on line 30, press F5: the editor shrinks to 17 rows, still
  shows lines 1-17, and the caret is off screen until a key moves it. Word wrap does the same (probed).
- Cause: `Editor.SetBounds` (`editor/editor.go`) keeps a visible caret in view when the width shrinks,
  but not when the height does.
- Fix: if the caret's row was visible before and is not after, scroll the least that shows it, in both
  wrap modes. A caret the user had already scrolled away from stays where it is.
- Keep it when the editor has no focus too, e.g. when Execute is run from the menu.

### A3. A name starting with `_` never opens suggestions (gossms, probed)

- `FROM _` and `FROM _Orders` open nothing, though `@_x`, `#_t` and `[_a` do. Ctrl+Space is not affected.
- Cause: `CompletionTrigger` (`tui/sqledit/editor.go`) tests `unicode.IsLetter` on the first rune;
  T-SQL allows `_` there, and so does tuikit's default trigger.
- Fix: test `sqltext.IsWordRune` and not a digit. Update the F1 line "a letter or '['".

## B. Improvements

- **B1.** Ctrl+Enter on a block's last statement also takes the block's `END`: `SELECT … \nEND`, which
  fails to parse (probed). It is what the trailing `ELSE` was. Clicking already leaves `END` out
  (`blockEnd` in `statementAt`, `internal/sqltext/statement.go`). `TestSelectStatementAtClickPicksTheRowsStatement`
  pins today's result, so three of its Ctrl+Enter cases change.
- **B2.** Enter leaves trailing spaces behind: twice after `    a` gives a line of four spaces (probed).
  Clear a line of blanks when Enter leaves it, but not inside a string literal, where they are data.
- **B3.** Enter before a space keeps that space: `    a,| b` gives `     b`, one column off its indent
  (probed). Drop the blanks right of the caret, with the same exception as B2. Fix together with B2, in `keyEnter`.
- **B4.** Double-click and Ctrl+F3 on `@id` take `id`, so Ctrl+F3 also counts the column `id`: 5 matches
  where the variable has 2. `#tmp` and `Price$` are cut the same way (probed). Add a word rule the host
  can set on `Editor` for these two; Ctrl+arrows keep `core.IsWordRune` (`docs/decisions.md`).
- **B5.** Replace All with a regular expression of `^` or `$` says "No matches" (probed), so a prefix or
  a comma cannot be added to every line that way. Let Replace All accept zero-width matches, empty lines
  included. Find Next must still skip them (`TestSearchZeroWidthMatchesAreSkipped`).
- **B6.** "In selection only" over a column selection says there are no matches in the selection, when
  there are (probed). Say that a column selection is not supported.
- **B7.** F3 does not say when it wraps: the line goes from "Match 2 of 2" to "Match 1 of 2" (probed).
  Add "(wrapped)", from `FindNext`, to the dialog's line and the status bar.
- **B8.** Ctrl+L and Ctrl+X on a line send the caret to column 1 of the next one (probed). Keep its column.

## Decisions

1. **A1, running.** Recommended: F5 on such a file still runs, with a note in Messages. Refusing, as the
   command line does, would block scripts whose bad bytes are only in a comment.
2. **A1, reading ANSI files.** Recommended: a separate change, "Reopen as Windows-1252", picked by the
   user. The encoding is still never guessed. It needs a new encoding in gokit's `textenc`.
3. **B1.** It changes a pinned result. Recommended: yes, for the same reason as `ELSE`.

## Order

1. A1, alone: it is the only one that loses data.
2. A2 and A3: small and independent.
3. B2 with B3, then B1, then the other B items, one change each.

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
- A2: also drag the splitter up over the caret, with word wrap on and off.
- A key or help change also updates `tui/help_dialog.go`.
- Per repo: `gofmt`, `go vet`, `staticcheck`, and in gossms `deadcode -test`; the full tests once at the end.
- Then drive the built binary (`docs/testing.md`).
