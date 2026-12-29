# Release Notes

What changed in the current goSSMS release. Detail, and every earlier release,
is in [CHANGELOG.md](CHANGELOG.md). Questions and feedback:
[goSSMS on Discord](https://discord.gg/JKdf7NQucR).

## v1.1.0 — 2026-12-29

### New

- Policy Management: edit, import/export, evaluate, history.
- Search Objects (Ctrl+P).
- Import Data, Export Data and data scripting.
- Deadlocks viewer.
- Transaction commit/rollback and open-transaction marker.
- Optional confirmation for destructive statements.
- Much wider IntelliSense.
- Editor: bracket matching, Go to Line, column select, invisible characters.
- Copy As INSERT, IN list or Markdown.
- Activity Monitor Sessions/Block filter.
- External data source file listing.
- Desktop file dialogs; open several files at once.
- Header database picker; query tab previews.
- CLI `job create`, `job set`, `job delete`.

### Fixes

- Lost or damaged text in file open, save and `.jsonl` import.
- Availability groups: stale-entry delete, distributed groups.
- Replication Monitor and properties showing wrong data.
- Ctrl+Enter statement selection, indent and tabs in literals.
- Role, permission and trigger gating.
- DBCC CHECKDB hang; lost connection and commit errors.
- Connect dialog on small terminals.

### Changes

- Classic is the default theme.
- New query tabs are named Q1, Q2.
- Programmability sits directly after Views.
- Delete confirmations default to **No**.
- Update check shows the Homebrew or APT command.
- `gosmo` v0.7.0, `tuikit` v0.3.1, `gokit` v0.0.4.
