# Plan: three bugs from the desktop file pickers

Status: proposed 2026-12-28, nothing changed yet. Delete this file when it is done.

Reviewed: the last 3 days of commits in gossms, gosmo and tuikit. All three bugs are
in gossms. No bug was found in gosmo or tuikit.

Shared cause: gossms 889034e sent local file prompts to tuikit's `ShowNative*`. The
desktop's picker does not block the TUI as the built-in dialog did, so a callback can
land on state that has since changed. All three were reproduced on the current tree in a
throwaway test, with a fake `zenity` and the fake server; not yet in the built binary.

## 1. Results To File runs on another database (most serious)

- Symptom: F5 asks "DELETE dbo.t, Database: master"; Yes; with the picker up, switch the
  window to `other`; pick a file. The DELETE runs in `other`.
- Cause: `runConfirmed` (`internal/tui/query_panel_exec.go`) re-checks only `executing`
  and `connected()` when the file is chosen. Reconnecting to another server gets past it too.
- Fix: capture `p.session` and `p.database` before the prompt. If either differs in the
  callback, run nothing and say so in the status bar.
- Tests: database switched, session replaced (both refuse); nothing changed (runs).

## 2. Generate Scripts uses an earlier sheet's choices

- Symptom: Script to a file, close the sheet with the picker up, reopen it on the same
  database, choose Data, then pick the file. The new sheet closes and the old choices
  are scripted. By reading, choices edited without closing the sheet are ignored too.
- Cause: `script` (`internal/tui/generate_scripts_dialog.go`) builds the request before
  the prompt, and `wanted` compares only visibility, connection and database name.
- Fix: `wanted` also requires the same `d.content` row, which each showing replaces.
  Build the request in the callback, repeating the "still loading" and "nothing ticked" checks.
- Tests: reopened sheet stays open and nothing runs; an edit under the picker is used.

## 3. Options > Browse fills in a later showing

- Symptom: Browse for the SQL script folder, cancel Options, reopen it, then pick. The
  abandoned folder lands in the new sheet, and OK saves it.
- Cause: `browseScriptFolder` (`internal/tui/options_dialog.go`) passes only `d.Visible`.
- Fix: capture the `d.fScriptFolder` row and require it unchanged in `wanted`. Check
  first whether Apply rebuilds the rows: a pick after Apply should still land.
- Tests: reopened sheet unchanged; pick in the same showing lands; pick after Apply lands.

## Order and verification

1. Write the failing tests first, sharing one fake-`zenity` helper (skipped on Windows
   and macOS). Then fix 1, 2, 3.
2. Add to `docs/ui-rules.md`: a picker callback re-checks what it captured, and `wanted`
   identifies the showing, not just visibility. `import_policy_dialog.go` is the model.
3. `gofmt`, `go vet`, `staticcheck`, `deadcode -test`; the `internal/tui` tests with
   `-race`; the full suite once.
4. Drive the built binary with a real `zenity` through each symptom, bug 1 on a
   disposable database on the test server.

No tuikit change is needed: its `ShowNativeFolder` comment already warns of this.
