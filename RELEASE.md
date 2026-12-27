# Release Notes

What changed in the current goSSMS release. Detail, and every earlier release,
is in [CHANGELOG.md](CHANGELOG.md). Questions and feedback:
[goSSMS on Discord](https://discord.gg/JKdf7NQucR).

## v1.0.3 — 2026-12-22

### New

- Execution plan Summary view, Operator Properties pane and toolbar.
- Triple-click or line-number click selects a statement.
- Ctrl+C on Activity Monitor Sessions and Block.
- Query Store report header.

### Fixes

- Database state sync between Object Explorer and Details.
- Connection timeout no longer limits queries.
- Cancelled reads no longer report partial results as success.
- Slow reads on large or wide databases.
- Held mouse input acting on replaced popups and panels.
- Trigger toggle, config loading and command-line name and date handling.

### Changes

- Plan single-key shortcuts removed; see F1.
- Table and Schema Details use folder tabs.
- Databases folder: *Avail. Data/Log* columns removed.
- Faster Databases, database Details, Indexes and Keys.
- Instance monitor tab on Managed Instance only.
- `gosmo` v0.6.2, `tuikit` v0.3.0, `gokit` v0.0.3.
