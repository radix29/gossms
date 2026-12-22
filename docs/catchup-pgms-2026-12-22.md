# Catch up gossms with pgms and tuikit

Compared: pgms `89b3cef`, tuikit `e452335`, gossms `4e771b6`. Six changes, most valuable first. No tuikit change is needed.

- **W1** **Autoscale the latency chart** (pgms `d2b3782`)
  - Activity Monitor > History > DATABASE IO is fixed at 0–250 ms, so sub-millisecond latency looks flat and spikes are clipped.
  - Drop `latencyScale` in `dashboard/history.go`. Percentage charts stay 0–100; Sample bars keep 0–50 ms, as pgms.
  - Port the axis, outlier and gap tests. Known cost: one spike compresses the rest until it leaves history.
- **W2** **Show no latency when there was no I/O** (pgms `d17de52`)
  - An interval without reads or writes plots as 0 ms, which reads as very fast. Use NaN: a gap in History, `n/a` in Sample.
  - Change `activity/fileio.go`; its idle test now expects 0. Check every `MsPer*` reader.
- **W3** **Lock role rows the login may not change** (tuikit `SetRowReadOnly`, pgms `lockUngrantable`)
  - Login > Server Roles and User > Membership: draw ✓/✗ plus a note instead of a checkbox the server will refuse.
  - This revises `docs/decisions.md` § Where the per-row answers are deliberately not stated: a banner could not say it, a row can.
  - Probe fixed roles and DENY ALTER on a role live, on majors 13 and 17, before writing the gate. Unknown stays editable.
- **W4** **Show the upgrade command in Check for Updates** (pgms `version/channel.go`)
  - Homebrew and APT installs get `brew upgrade` or `apt` with Copy Command, not a download link. Store and archive installs are unchanged.
- **W5** **Highlight the first item when a key opens the Object Explorer menu** (pgms `hoverFirstItem`)
  - Shift+F10 then Enter acts at once, as in tuikit's grids. Right-click still highlights nothing.
- **W6** **Keep the filter visible in the log viewer** (tuikit `ReserveField`)
  - On narrow panels, buttons go behind More before the filter disappears.

**Docs:** remove the `scrollCol` entry from `docs/open-threads.md` once checked in the binary (fixed by tuikit `70604ca`); update `decisions.md` for W3.

**Checks:** tests per W step, then vet, staticcheck, deadcode and `-race` on `activity` and `tui`. Drive the binary in tmux against the live server: History idle and under load, both role pages as a limited login, the menu key, a narrow log viewer.

**Left out:** PostgreSQL-only features (topology, replication, cron, globals), and pgms's own review steps (its W58–W72), which are not implemented there yet.

**Your call:** W3 and W6 change behaviour you chose earlier; strike either if you still prefer it. You commit; I will not.
