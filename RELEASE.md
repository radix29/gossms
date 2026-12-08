# Release Notes

What changed in the current goSSMS release. Detail, and every earlier release,
is in [CHANGELOG.md](CHANGELOG.md). Questions and feedback:
[goSSMS on Discord](https://discord.gg/7YVKzB3vZ).

## v1.0.1 — 2026-12-08

### New

- Fabric Data Warehouse Activity Monitor.
- Table and View Details panels; procedures, functions and triggers show their SQL definition.
- Open `.sql` files from the command line or desktop.
- Midnight Commander tree and Details styling.
- Statistics dialog: `AUTO_DROP`, `PERSIST_SAMPLE_PERCENT`.
- Microsoft Store submission workflow and privacy policy.

### Fixes

- Name matching ignores trailing spaces and respects case-sensitive servers.
- Write safety: hidden foreign keys, edge constraints, cascades.
- CLR user-defined type columns no longer panic.
- Details focus and F5 refresh keep their state.
- Consistent Activity Monitor, Replication and Profiler headers and Refresh.

### Changes

- `gosmo` v0.6.0, `tuikit` v0.2.1.
- Shared panel titles and Refresh button.
