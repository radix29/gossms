# Release Notes

What changed in the current goSSMS release. Detail, and every earlier release,
is in [CHANGELOG.md](CHANGELOG.md). Questions and feedback:
[goSSMS on Discord](https://discord.gg/7YVKzB3vZ).

## v1.0.2 — 2026-12-15

### New

- Login, Server Role, Database Role, User and Schema details.
- **Used by** dependencies for tables, views, procedures and functions.
- Footer function-key bar and vertical splitter.
- Fabric blocking monitor and Query Insights browsing.
- Tree style option; plan view operator tooltip.

### Fixes

- Object Explorer and Details refresh, focus and preview races.
- Popup corruption and modal key leaks.
- Dashboard focus and partial read failures.
- `SET NOEXEC ON` commits and transaction state.
- Undersized terminal handling.

### Changes

- `gosmo` v0.6.1, `tuikit` v0.2.2, `gokit` v0.0.2.
