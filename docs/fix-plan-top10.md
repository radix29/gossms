# Fix plan: top 10 fixable issues

Checked 2026-12-23 against the source of gossms, gosmo, tuikit and gokit, listed in implementation order.
Excluded: anything needing Azure, MI, Fabric, a CS server or an upstream driver fix.
Each fix starts with a regression test that fails on the current code.

- **W1** **gosmo: `ScriptServerRole` silently omits hidden members** (`server_role.go`, `scripter_server.go:211`)
  - Count `sys.server_role_members` rows against the visible names; add a leading comment with the number missing. DROP stays unchanged.
  - Test offline, then live on 17 with a login holding only VIEW DEFINITION on the role.
- **W2** **tuikit: an open Pool popup goes dead when the window shrinks** (`containers/choice_picker.go:22`)
  - `SetBounds` invalidates the choices but leaves the menu open with every item disabled. Close that menu, only if it is still this picker's.
- **W3** **tuikit: opening a choice list is quadratic** (`containers/choice_selector.go`, `Show`)
  - Each option re-reads all `Values` (2,001 reads for 2,000 options). Read once per open and per draw pass; recheck live on choose, so a withdrawn value never runs.
- **W4** **tuikit: dialog warnings are hard to read in Light, MC and MCRetro** (`theme/palette.go`)
  - Contrast is 3.73, 1.72 and 3.26:1. Darken `DialogWarning`, then delete the three lowered floors in `theme/contrast_test.go`.
- **W5** **gossms: Log Viewer can read the wrong archive after an external rotation** (`log_viewer_files.go`, `log_viewer_load.go`)
  - Archives are picked by number only. Keep the listed archive date with the pick, compare it with a fresh enumeration before reading, and on a mismatch refresh the list and ask to pick again.
- **W6** **gossms: Users folder is read twice, and its tree can show Loading beside a filled Details** (`detail_browser_security.go:150`, `explorer_database_security.go:189`)
  - Add a `NodeUsers` provider to `listingProviders`, used by both panes. Assert one listing read. This fixes the double read; the live Fabric delay is still unmeasured.
- **W7** **gossms: Connect dialog shows no fields at 80x12** (reproduced; `connect_dialog_draw.go:20`)
  - On short terminals, give Custom Properties' rows to the tab, keeping them reachable. Extend the small-terminal test, now 14 rows and up, down to 12.
- **W8** **gossms: selecting a snapshot does not update its tree state** (`explorer_databases.go:264`)
  - Let its Details read call `syncDatabaseState`, and accept `NodeDatabaseSnapshot` there.
- **W9** **gossms: F1 help is wrong about Ctrl+Up/Down** (`help_dialog.go:137`)
  - Say it resizes only while the results have focus.
- **W10** **gossms: Plan Compare captions keep a leading `;`** (`plan_compare_panel.go:176`)
  - Trim leading separators in the caption and the statement menu, not in the stored text.

## Order and checks

- In W order: libraries first (W1-W4), then gossms (W5-W10). One item at a time.
- Per item: the changed package's tests, plus `-race` for W5, W6 and W8. Drive the binary in tmux for all but W1 and W3.
- At the end, once: the full suites, `go vet`, `staticcheck` and `deadcode` in gossms, gosmo and tuikit.
- Close fixed items in `open-threads.md`, and delete two that are already fixed: Help viewer Home/End, and the Details grid keeping `scrollCol`.
- No commits: you commit each repo when it is ready.

## Not in the ten

- gokit: Windows lock timeouts under load are its only recorded issue. The cause is unknown, so there is nothing to fix yet.
- Intermittent `TestReviewGenericChildTransientRecovery`: passed 5 of 5 here without `-race`; needs a reproduction first.
