# Release Notes

What changed in the current goSSMS release. Detail, and every earlier release,
is in [CHANGELOG.md](CHANGELOG.md). Questions and feedback:
[goSSMS on Discord](https://discord.gg/JKdf7NQucR).

## v1.1.0 — 2026-12-29

### New

- Policy Management.
- Search Objects (Ctrl+P).
- Import/Export Data and data scripting.
- Deadlocks viewer.
- Commit/rollback and open-transaction marker.
- Confirm destructive statements (optional).
- Much wider IntelliSense.
- Bracket matching, Go to Line, column select.
- Copy As INSERT, IN list, Markdown.
- Activity Monitor filter.
- External data source file listing.
- Desktop file dialogs, multi-file open.
- Database picker, query tab previews.
- Configuration-only AG replicas.
- CLI `job create/set/delete`.

### Fixes

- Damaged or lost text in files and imports.
- Availability groups: delete, failover, suspend/resume, dashboard.
- Replication views.
- Statement selection and indentation.
- Permission gating.
- DBCC CHECKDB hang, connection and commit errors.
- Connect dialog on small terminals.

### Changes

- Classic is the default theme.
- Query tabs named Q1, Q2.
- Programmability follows Views.
- Delete confirmations default to **No**.
- Update check shows the Homebrew/APT command.
- `gosmo` v0.7.2, `tuikit` v0.3.1, `gokit` v0.0.4.
